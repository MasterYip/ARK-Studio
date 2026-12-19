// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Floating Modal dialog for configuring Assistant API endpoint, credentials,
// dry-run /models auto-detection, searchable autocomplete & multi-model selection.

import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { openModal, toast } from "./components.js";
import {
  API_PROVIDER_PRESETS,
  normalizeModelList,
  addModelToList,
  removeModelFromList,
  filterModels,
} from "./assistant-models-model.js";
import {
  probeAssistantModels,
  sourceLabelFor,
  renderHierarchyStrip,
  createModelAutocompleteInput,
} from "./assistant-models-ui.js";

const EFFORT_VALUES = ["low", "medium", "high", "max"];
const PERM_VALUES = ["read_only", "read_write", "full_access"];

/**
 * Floating modal dialog for configuring Assistant API endpoint, credentials,
 * dry-run /models auto-detection, searchable autocomplete & multi-model selection.
 */
export function openAssistantConfigModal({
  layer = "personal", // "personal" | "project" | "global"
  title = "",
  initial = {},
  placeholders = {},
  sources = {},
  inherited = {},
  keyEnvs = [],
  focusModels = false,
  notify = toast,
  onTest = null,
  onSave = null,
} = {}) {
  let detectedModels = [];
  let enabledModels = normalizeModelList(initial.models);
  let detectFilter = "";
  let modelsTouched = false;

  const baseInput = h("input", {
    class: "input", type: "url", "data-modal-base-url": "",
    value: initial.base_url || "",
    placeholder: placeholders.base_url || "https://api.openai.com/v1",
  });
  const protocolSelect = h("select", { class: "select am-protocol-select", "data-modal-protocol": "" },
    // i18n-ignore: protocol identifiers
    h("option", { value: "auto" }, t("settings.api.protocol_auto")),
    h("option", { value: "openai" }, "OpenAI"), // i18n-ignore: protocol brand
    h("option", { value: "anthropic" }, "Anthropic")); // i18n-ignore: protocol brand

  const keyInput = layer !== "project"
    ? h("input", {
      class: "input", type: "password", autocomplete: "new-password", "data-modal-api-key": "",
      placeholder: placeholders.key || t("settings.api.paste_key"),
    })
    : null;
  const envInput = layer === "project"
    ? h("input", {
      class: "input", type: "text", "data-modal-api-key-env": "",
      value: initial.api_key_env || "",
      placeholder: placeholders.env || t("settings.api.env_placeholder"),
    })
    : null;

  const getEffectiveBase = () => baseInput.value.trim() || inherited.base_url || "";
  const defaultModelAc = createModelAutocompleteInput({
    initialValue: initial.model || "",
    placeholder: placeholders.model || "gpt-4o",
    getBaseUrl: getEffectiveBase,
    getDetected: () => detectedModels,
    getEnabled: () => enabledModels,
    dataAttr: "data-modal-default-model",
    onSelect: (id) => {
      if (enabledModels.length && !enabledModels.includes(id)) {
        enabledModels = [id, ...enabledModels];
        modelsTouched = true;
        renderSelectedModels();
        renderDetectedList();
      }
      syncTags();
    },
    onInput: () => syncTags(),
  });

  const effortSelect = h("select", { class: "select", "data-modal-effort": "" },
    h("option", { value: "" }, placeholders.effortLabel || t("settings.inherit_placeholder")),
    ...EFFORT_VALUES.map((v) => h("option", { value: v }, t(`settings.api.effort_${v}`))));
  effortSelect.value = initial.reasoning_effort || "";

  const permAttr = layer === "global" ? "data-server-assistant-permission-mode" : "data-assistant-permission-mode";
  const permSelect = layer !== "project"
    ? h("select", { class: "select", [permAttr]: "" },
      h("option", { value: "" }, placeholders.permLabel || t("settings.inherit_placeholder")),
      ...PERM_VALUES.map((v) => h("option", { value: v }, t(`settings.api.permission_${v}`))))
    : null;
  if (permSelect) permSelect.value = initial.permission_mode || "";

  const timeoutInput = layer === "global"
    ? h("input", {
      class: "input", type: "number", min: "5", max: "600", step: "1", "data-modal-timeout": "",
      value: initial.timeout != null ? String(initial.timeout) : "",
      placeholder: placeholders.timeout || "90",
    })
    : null;

  const baseTag = h("span", { class: "inherit-source-tag" });
  const modelTag = h("span", { class: "inherit-source-tag" });
  const credTag = h("span", { class: "inherit-source-tag" });
  const effortTag = h("span", { class: "inherit-source-tag" });
  const permTag = h("span", { class: "inherit-source-tag" });

  const syncTagEl = (el, own, inheritedSrc) => {
    const ownSrc = layer === "global" ? "global" : layer;
    if (own) {
      el.textContent = sourceLabelFor(ownSrc);
      el.className = "inherit-source-tag is-own";
    } else if (inheritedSrc && inheritedSrc !== "none") {
      el.textContent = t("settings.inherit_badge", { source: sourceLabelFor(inheritedSrc) });
      el.className = "inherit-source-tag";
    } else {
      el.textContent = sourceLabelFor("none");
      el.className = "inherit-source-tag";
    }
  };
  const syncTags = () => {
    syncTagEl(baseTag, Boolean(baseInput.value.trim()), sources.base_url);
    syncTagEl(modelTag, Boolean(defaultModelAc.input.value.trim()), sources.model);
    syncTagEl(effortTag, Boolean(effortSelect.value), sources.effort);
    if (permSelect) syncTagEl(permTag, Boolean(permSelect.value), sources.permission_mode);
    const hasOwnCred = layer === "project"
      ? Boolean(envInput?.value.trim())
      : Boolean(sources.keyOwn || keyInput?.value.trim());
    syncTagEl(credTag, hasOwnCred, sources.key);
  };
  baseInput.addEventListener("input", () => { syncTags(); defaultModelAc.refresh(); addModelAc.refresh(); });
  effortSelect.addEventListener("change", syncTags);
  permSelect?.addEventListener("change", syncTags);
  keyInput?.addEventListener("input", syncTags);
  envInput?.addEventListener("input", syncTags);

  const selectedHost = h("div", { class: "am-modal-selected-list", "data-modal-selected-models": "" });
  const clearModelsBtn = h("button", {
    class: "btn xs ghost", type: "button",
    onclick: () => {
      enabledModels = [];
      modelsTouched = true;
      renderSelectedModels();
      renderDetectedList();
    },
  }, t("settings.api.clear_models"));

  const renderSelectedModels = () => {
    clear(selectedHost);
    clearModelsBtn.hidden = enabledModels.length === 0;
    const defModel = defaultModelAc.input.value.trim() || inherited.model || "";
    if (!enabledModels.length) {
      selectedHost.append(h("div", { class: "muted small" }, t("settings.api.modal_models_empty")));
      return;
    }
    for (const m of enabledModels) {
      const isDef = m === defModel;
      selectedHost.append(h("div", { class: `am-model-chip${isDef ? " is-default" : ""}`, "data-selected-model": m },
        h("span", { class: "mono" }, m),
        isDef
          ? h("span", { class: "am-chip-def-tag" }, t("settings.api.default_badge"))
          : h("button", {
            class: "am-chip-action", type: "button", title: t("settings.api.set_default"),
            onclick: () => { defaultModelAc.input.value = m; syncTags(); renderSelectedModels(); },
          }, icon("star", "sm")),
        h("button", {
          class: "am-chip-remove", type: "button", title: t("action.remove"),
          "aria-label": `${t("action.remove")} ${m}`,
          onclick: () => {
            enabledModels = removeModelFromList(enabledModels, m);
            modelsTouched = true;
            renderSelectedModels();
            renderDetectedList();
          },
        }, icon("x", "sm"))));
    }
  };

  const addOneModel = (raw) => {
    const res = addModelToList(enabledModels, raw);
    if (!res.valid) {
      notify(t(res.limitReached ? "settings.api.models_limit_reached" : "settings.api.model_invalid"), "err");
      return;
    }
    if (res.added) {
      enabledModels = res.list;
      modelsTouched = true;
      if (!defaultModelAc.input.value.trim()) {
        defaultModelAc.input.value = res.name;
        syncTags();
      }
      renderSelectedModels();
      renderDetectedList();
    }
  };

  const addModelAc = createModelAutocompleteInput({
    placeholder: t("settings.api.add_model_placeholder"),
    getBaseUrl: getEffectiveBase,
    getDetected: () => detectedModels,
    getEnabled: () => enabledModels,
    addMode: true,
    dataAttr: "data-modal-add-model",
    onSelect: (id) => addOneModel(id),
  });

  const detectStatus = h("div", { class: "am-detect-status", hidden: true, "data-modal-detect-status": "" });
  const detectFilterInput = h("input", {
    class: "input am-detect-filter", type: "search",
    placeholder: t("settings.api.detect_filter_placeholder"),
    "data-modal-detect-filter": "",
  });
  const detectedGrid = h("div", { class: "am-detected-grid", "data-modal-detected-list": "" });
  const detectedBox = h("div", { class: "am-detected-box", hidden: true },
    h("div", { class: "am-detected-bar" },
      detectFilterInput,
      h("button", {
        class: "btn xs ghost", type: "button",
        onclick: () => {
          const matches = filterModels(detectedModels, detectFilter);
          for (const m of matches) {
            const r = addModelToList(enabledModels, m);
            if (r.added) enabledModels = r.list;
          }
          modelsTouched = true;
          if (!defaultModelAc.input.value.trim() && enabledModels[0]) {
            defaultModelAc.input.value = enabledModels[0];
            syncTags();
          }
          renderSelectedModels();
          renderDetectedList();
        },
      }, t("settings.api.select_filtered"))),
    detectedGrid);

  const renderDetectedList = () => {
    detectedBox.hidden = detectedModels.length === 0;
    if (!detectedModels.length) return;
    clear(detectedGrid);
    const filtered = filterModels(detectedModels, detectFilter).slice(0, 120);
    const selSet = new Set(enabledModels);
    if (!filtered.length) {
      detectedGrid.append(h("div", { class: "muted small" }, t("settings.api.ac_empty")));
      return;
    }
    for (const id of filtered) {
      const checked = selSet.has(id);
      const cb = h("input", { type: "checkbox", checked });
      cb.addEventListener("change", () => {
        if (cb.checked) {
          const r = addModelToList(enabledModels, id);
          if (r.added) enabledModels = r.list;
        } else {
          enabledModels = removeModelFromList(enabledModels, id);
        }
        modelsTouched = true;
        if (cb.checked && !defaultModelAc.input.value.trim()) {
          defaultModelAc.input.value = id;
          syncTags();
        }
        renderSelectedModels();
      });
      detectedGrid.append(h("label", { class: `am-detected-item${checked ? " is-checked" : ""}`, "data-detected-model": id },
        cb, h("span", { class: "mono" }, id)));
    }
  };
  detectFilterInput.addEventListener("input", () => {
    detectFilter = detectFilterInput.value;
    renderDetectedList();
  });

  const detectBtn = h("button", {
    class: "btn sm primary", type: "button", "data-assistant-detect-models": "",
  }, icon("search", "sm"), t("settings.api.detect_models"));

  detectBtn.onclick = async () => {
    detectBtn.disabled = true;
    detectStatus.hidden = false;
    detectStatus.className = "am-detect-status";
    detectStatus.textContent = t("settings.api.detecting_models");
    try {
      const res = await probeAssistantModels({
        layer,
        base_url: baseInput.value.trim(),
        api_key: keyInput?.value.trim() || "",
        api_key_env: envInput?.value.trim() || "",
        protocol: protocolSelect.value,
      });
      if (res?.ok) {
        detectedModels = normalizeModelList(res.models || []);
        detectStatus.className = "am-detect-status is-ok";
        detectStatus.textContent = t("settings.api.detect_ok", {
          count: detectedModels.length,
          protocol: res.protocol || "openai",
          ms: res.latency_ms ?? 0,
        });
        renderDetectedList();
        defaultModelAc.refresh();
        addModelAc.refresh();
      } else {
        detectedModels = [];
        renderDetectedList();
        detectStatus.className = "am-detect-status is-warn";
        detectStatus.textContent = t("settings.api.detect_manual_fallback", {
          error: res?.error || t("settings.api.detect_unavailable"),
        });
      }
    } catch (err) {
      detectStatus.className = "am-detect-status is-err";
      detectStatus.textContent = t("settings.api.detect_manual_fallback", {
        error: err?.message || t("settings.api.detect_unavailable"),
      });
    } finally {
      detectBtn.disabled = false;
    }
  };

  const presetsRow = h("div", { class: "assistant-api-presets am-modal-presets" },
    h("span", { class: "assistant-api-presets-label" }, t("settings.api.presets_label")),
    ...API_PROVIDER_PRESETS.map((preset) => h("button", {
      class: "btn xs ghost assistant-api-preset-chip", type: "button",
      title: `${preset.baseUrl} · ${preset.model}`,
      onclick: () => {
        baseInput.value = preset.baseUrl;
        defaultModelAc.input.value = preset.model;
        protocolSelect.value = preset.protocol || "auto";
        if (keyInput && preset.defaultKey && !keyInput.value.trim()) keyInput.value = preset.defaultKey;
        syncTags();
        defaultModelAc.refresh();
        addModelAc.refresh();
      },
    }, preset.label)));

  const envChipsRow = layer === "project" && Array.isArray(keyEnvs) && keyEnvs.length
    ? h("div", { class: "am-env-chips" },
      ...keyEnvs.slice(0, 10).map((item) => h("button", {
        class: `btn xs ghost${item.set ? " is-env-set" : ""}`, type: "button",
        onclick: () => { envInput.value = item.name; syncTags(); },
      }, h("span", { class: "mono" }, item.name))))
    : null;

  const buildDraft = () => {
    const draft = {
      base_url: baseInput.value.trim(),
      model: defaultModelAc.input.value.trim(),
      reasoning_effort: effortSelect.value,
      models_touched: modelsTouched,
      models: modelsTouched ? (enabledModels.length ? enabledModels.slice() : null) : undefined,
    };
    if (layer === "project") {
      draft.api_key_env = envInput?.value.trim() || "";
    } else {
      draft.permission_mode = permSelect?.value || "";
      if (keyInput?.value.trim()) draft.api_key = keyInput.value.trim();
      if (layer === "global" && timeoutInput) draft.timeout = timeoutInput.value.trim();
    }
    return draft;
  };

  const field = (labelText, tagEl, ctrl, full = false, help = null) => h("div", { class: `field${full ? " full" : ""}` },
    h("div", { class: "field-label-row" }, h("label", null, labelText), tagEl),
    ctrl,
    help);

  const testBanner = h("div", { class: "am-detect-status", hidden: true });
  const body = h("div", { class: "am-modal-body", "data-assistant-modal": layer },
    renderHierarchyStrip(layer),
    presetsRow,
    h("div", { class: "assistant-api-grid am-modal-grid" },
      field(t("settings.api.base_url"), baseTag, h("div", { class: "am-url-row" }, baseInput, protocolSelect), true),
      layer === "project"
        ? field(t("settings.credential"), credTag, h("div", { class: "stack tight" }, envInput, envChipsRow), true)
        : field(t("settings.api.key"), credTag, keyInput, true)),
    h("div", { class: "am-modal-models-card" },
      h("div", { class: "am-models-head" },
        h("span", { class: "am-models-title" }, t("settings.api.models_section_title")),
        h("div", { class: "am-models-head-actions" }, clearModelsBtn, detectBtn)),
      detectStatus,
      detectedBox,
      field(t("settings.api.default_model_label"), modelTag, defaultModelAc.el, true),
      h("div", { class: "am-add-model-row" },
        addModelAc.el,
        h("button", {
          class: "btn sm ghost", type: "button",
          onclick: () => addOneModel(addModelAc.input.value),
        }, icon("plus", "sm"), t("settings.api.add_model_btn"))),
      selectedHost),
    h("div", { class: "assistant-api-grid am-modal-grid" },
      field(t("settings.api.effort"), effortTag, effortSelect),
      timeoutInput ? field(t("settings.server.assistant_timeout"), null, timeoutInput) : null,
      permSelect ? field(t("settings.api.permission_mode"), permTag, permSelect, true,
        h("span", { class: "muted small" }, t("settings.api.permission_mode_help"))) : null),
    testBanner);

  syncTags();
  renderSelectedModels();

  const actions = [];
  if (typeof onTest === "function") {
    actions.push({
      label: t("settings.api.test"),
      ghost: true,
      onClick: async () => {
        testBanner.hidden = false;
        testBanner.className = "am-detect-status";
        testBanner.textContent = t("action.loading");
        try {
          const res = await onTest(buildDraft());
          const ms = res?.latency_ms ?? res?.elapsed_ms;
          const label = `API OK · ${res?.model || defaultModelAc.input.value.trim() || inherited.model || ""}${ms != null ? ` · ${ms} ms` : ""}`; // i18n-ignore: status line
          testBanner.className = "am-detect-status is-ok";
          testBanner.textContent = label;
          notify(label, "ok");
        } catch (err) {
          const msg = t("settings.api.test_failed", { error: err?.message || t("simple_feed.error") });
          testBanner.className = "am-detect-status is-err";
          testBanner.textContent = msg;
          notify(msg, "err");
        }
        return false;
      },
    });
  }
  actions.push(
    { spacer: true },
    { label: t("action.cancel"), ghost: true },
    {
      label: t("action.save"),
      primary: true,
      onClick: async () => {
        const ok = await onSave?.(buildDraft());
        return ok === false ? false : undefined;
      },
    },
  );

  const modal = openModal({
    title: title || t("settings.api.modal_title"),
    body,
    actions,
    wide: true,
  });
  setTimeout(() => {
    if (focusModels && addModelAc.input.isConnected) addModelAc.input.focus();
    else if (baseInput.isConnected && !baseInput.value.trim()) baseInput.focus();
  }, 40);
  return modal;
}
