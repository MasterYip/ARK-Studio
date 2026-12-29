// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Floating visual modal editor and inline summary trigger for the official
// Session Fallback Chain priority list (T-1186).

import { h, clear } from "./dom.js";
import { t, hasKey } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { openModal } from "./components.js";
import {
  FALLBACK_ACCESS_MODES,
  FALLBACK_CHAIN_MAX_ITEMS,
  FALLBACK_CHAIN_MAX_RUNES,
  FALLBACK_EFFORTS,
  emptyFallbackEntry,
  extractAccountChoices,
  extractPlatformChoices,
  formatFallbackChainJson,
  moveFallbackEntry,
  parseEditableFallbackChain,
  removeFallbackEntry,
  runeCount,
  serializeFallbackChain,
  summarizeFallbackEntry,
  validateFallbackChainEntries,
} from "./fallback-chain-editor-model.js";

let modalSeq = 0;

function effortLabel(val) {
  if (!val) return t("plugins.fallback_chain.effort.default");
  const key = `plugins.fallback_chain.effort.${val}`;
  return hasKey(key) ? t(key) : t("plugins.fallback_chain.editor.field_effort_custom", { val });
}

function accessLabel(val) {
  if (!val) return t("plugins.fallback_chain.access.keep");
  const key = `plugins.fallback_chain.access.${val}`;
  return hasKey(key) ? t(key) : t("plugins.fallback_chain.editor.field_access_custom", { val });
}

function formatError(key, params = {}) {
  return key ? t(key, params) : "";
}

function makeGripHandle() {
  const dots = Array.from({ length: 6 }, () => h("span", { class: "fc-grip-dot", "aria-hidden": "true" }));
  return h("button", {
    class: "fc-drag-handle",
    type: "button",
    title: t("plugins.fallback_chain.editor.drag_handle"),
    "aria-label": t("plugins.fallback_chain.editor.drag_handle"),
    dataset: { fcHandle: "1" },
  }, h("span", { class: "fc-grip-grid", "aria-hidden": "true" }, ...dots));
}

function populatePlatformSelect(selectEl, currentPlatform, platformChoices) {
  clear(selectEl);
  const cur = String(currentPlatform || "").trim().toLowerCase();
  const options = [];
  if (!cur) {
    options.push(h("option", { value: "", selected: true }, t("plugins.fallback_chain.editor.field_platform_placeholder")));
  }
  for (const choice of platformChoices) {
    let text = choice.label;
    if (choice.id === "shell") {
      text = t("plugins.fallback_chain.editor.platform_shell_invalid");
    } else if (choice.custom) {
      text = t("plugins.fallback_chain.editor.platform_custom", { id: choice.id });
    }
    options.push(h("option", { value: choice.id, selected: choice.id === cur }, text));
  }
  selectEl.append(...options);
  selectEl.value = cur;
}

function populateDatalist(listEl, items) {
  clear(listEl);
  for (const item of items) {
    if (typeof item === "string") {
      listEl.appendChild(h("option", { value: item }));
    } else {
      listEl.appendChild(h("option", { value: item.id }, item.label && item.label !== item.id ? item.label : ""));
    }
  }
}

/**
 * Open the floating visual modal editor for a Session Fallback Chain JSON value.
 * Calls `onSave(compactJson)` when validated and saved.
 */
export function openFallbackChainModal({ value = "[]", onSave = null, disabled = false, label = "" } = {}) {
  const uid = `fc-${++modalSeq}`;
  const rawInitial = typeof value === "string" ? value : String(value ?? "[]");
  const parsedInitial = parseEditableFallbackChain(rawInitial);
  let entries = parsedInitial.entries.map((item) => ({ ...item }));
  let providersPayload = null;
  let accountsPayload = null;
  let disposed = false;
  let rawDirty = Boolean(parsedInitial.error);
  let dragFromIndex = -1;
  let highlightedIndex = -1;

  const getPlatforms = () => extractPlatformChoices(
    providersPayload,
    entries.map((item) => item.platform).filter(Boolean),
  );

  const countPill = h("span", { class: "pill t-tabular", dataset: { fcCount: "1" } });
  const runePill = h("span", { class: "pill t-tabular", dataset: { fcRunes: "1" } });
  const errorBanner = h("div", {
    class: "fc-error-banner",
    role: "alert",
    hidden: true,
    dataset: { fcError: "1" },
  });
  const listEl = h("div", { class: "fc-step-list", dataset: { fcList: "1" } });
  const addBtn = h("button", {
    class: "btn ghost sm fc-add-btn",
    type: "button",
    disabled,
    dataset: { fcAdd: "1" },
  }, icon("plus", "sm"), t("plugins.fallback_chain.editor.add_step"));

  const rawStatus = h("span", { class: "pill fc-raw-status", hidden: true, dataset: { fcRawStatus: "1" } });
  const rawErrorEl = h("div", { class: "fc-raw-error", role: "alert", hidden: true, dataset: { fcRawError: "1" } });
  const rawArea = h("textarea", {
    class: "input fc-raw-textarea",
    rows: "6",
    spellcheck: "false",
    disabled,
    "aria-label": t("plugins.fallback_chain.editor.raw_json_toggle"),
    dataset: { fcRawInput: "1" },
  }, parsedInitial.error ? rawInitial : formatFallbackChainJson(entries));
  const rawApplyBtn = h("button", {
    class: "btn sm",
    type: "button",
    disabled,
    dataset: { fcRawApply: "1" },
  }, t("plugins.fallback_chain.editor.raw_json_apply"));
  const rawFormatBtn = h("button", {
    class: "btn ghost sm",
    type: "button",
    disabled,
    dataset: { fcRawFormat: "1" },
  }, t("plugins.fallback_chain.editor.raw_json_format"));

  const rawDetails = h("details", {
    class: "fc-raw-details",
    open: Boolean(parsedInitial.error),
    dataset: { fcRawDetails: "1" },
  },
    h("summary", { class: "fc-raw-summary" },
      h("span", null, t("plugins.fallback_chain.editor.raw_json_toggle")),
      rawStatus),
    h("div", { class: "fc-raw-body" },
      h("p", { class: "fc-raw-hint" }, t("plugins.fallback_chain.editor.raw_json_hint")),
      rawArea,
      rawErrorEl,
      h("div", { class: "fc-raw-actions" }, rawFormatBtn, rawApplyBtn)));

  const showError = (msg, cardIndex = -1) => {
    highlightedIndex = cardIndex;
    errorBanner.textContent = msg;
    errorBanner.hidden = !msg;
    listEl.querySelectorAll(".fc-step-card").forEach((card, i) => {
      const invalid = cardIndex >= 0 && i === cardIndex;
      card.classList.toggle("is-invalid", invalid);
      if (invalid) card.scrollIntoView?.({ block: "nearest", behavior: "smooth" });
    });
  };

  const setRawStatus = (text, tone = "") => {
    if (!text) {
      rawStatus.hidden = true;
      rawStatus.textContent = "";
      rawStatus.className = "pill fc-raw-status";
      return;
    }
    rawStatus.hidden = false;
    rawStatus.textContent = text;
    rawStatus.className = `pill fc-raw-status ${tone}`.trim();
  };

  const inspectRawText = (text) => {
    const parsed = parseEditableFallbackChain(text);
    if (parsed.error) {
      return { ok: false, error: formatError(parsed.errorKey, parsed.errorParams), entries: parsed.entries };
    }
    const checked = validateFallbackChainEntries(parsed.entries);
    if (!checked.ok) {
      return { ok: false, error: formatError(checked.errorKey, checked.errorParams), entries: checked.entries, errorIndex: checked.errorIndex };
    }
    return { ok: true, error: "", entries: checked.entries, json: checked.json };
  };

  const refreshMeta = () => {
    const count = entries.length;
    const compact = serializeFallbackChain(entries);
    const runes = runeCount(compact);
    countPill.textContent = t("plugins.fallback_chain.editor.count_badge", { n: count, max: FALLBACK_CHAIN_MAX_ITEMS });
    countPill.className = `pill t-tabular${count > FALLBACK_CHAIN_MAX_ITEMS ? " bad" : count === FALLBACK_CHAIN_MAX_ITEMS ? " warn" : ""}`;
    runePill.textContent = t("plugins.fallback_chain.editor.rune_badge", { len: runes, max: FALLBACK_CHAIN_MAX_RUNES });
    const runeTone = runes > FALLBACK_CHAIN_MAX_RUNES ? " bad" : runes > FALLBACK_CHAIN_MAX_RUNES * 0.85 ? " warn" : "";
    runePill.className = `pill t-tabular${runeTone}`;
    addBtn.disabled = disabled || count >= FALLBACK_CHAIN_MAX_ITEMS;
    if (!rawDirty) {
      rawArea.value = formatFallbackChainJson(entries);
      rawErrorEl.hidden = true;
      rawErrorEl.textContent = "";
      setRawStatus("");
    }
  };

  const refreshCardDatalists = (card, platform) => {
    const choices = getPlatforms();
    const matched = choices.find((c) => c.id === String(platform || "").toLowerCase());
    const modelList = card.querySelector("[data-fc-model-list]");
    const accountList = card.querySelector("[data-fc-account-list]");
    if (modelList) populateDatalist(modelList, matched?.models || []);
    if (accountList) populateDatalist(accountList, extractAccountChoices(accountsPayload, platform));
  };

  const syncAllPlatformSelects = () => {
    const choices = getPlatforms();
    listEl.querySelectorAll(".fc-step-card").forEach((card, idx) => {
      const sel = card.querySelector("[data-fc-field='platform']");
      if (sel && entries[idx]) populatePlatformSelect(sel, entries[idx].platform, choices);
      if (entries[idx]) refreshCardDatalists(card, entries[idx].platform);
    });
  };

  const renderList = (focusIndex = -1) => {
    clear(listEl);
    if (entries.length === 0) {
      listEl.appendChild(h("div", { class: "fc-empty", dataset: { fcEmpty: "1" } },
        icon("layers", "sm"),
        h("div", { class: "fc-empty-title" }, t("plugins.fallback_chain.editor.empty_list_title")),
        h("div", { class: "fc-empty-hint" }, t("plugins.fallback_chain.editor.empty_list_hint"))));
      refreshMeta();
      return;
    }

    const platformChoices = getPlatforms();
    entries.forEach((entry, idx) => {
      const modelListId = `${uid}-models-${idx}`;
      const accountListId = `${uid}-accounts-${idx}`;
      const summaryEl = h("span", { class: "fc-step-summary", dataset: { fcSummary: String(idx) } }, summarizeFallbackEntry(entry));
      const handleEl = makeGripHandle();
      if (disabled) handleEl.disabled = true;

      const upBtn = h("button", {
        class: "icon-btn sm",
        type: "button",
        disabled: disabled || idx === 0,
        title: t("plugins.fallback_chain.editor.move_up"),
        "aria-label": t("plugins.fallback_chain.editor.move_up"),
        dataset: { fcUp: String(idx) },
        onclick: () => {
          entries = moveFallbackEntry(entries, idx, idx - 1);
          showError("");
          renderList();
        },
      }, icon("arrowUp", "sm"));

      const downBtn = h("button", {
        class: "icon-btn sm",
        type: "button",
        disabled: disabled || idx === entries.length - 1,
        title: t("plugins.fallback_chain.editor.move_down"),
        "aria-label": t("plugins.fallback_chain.editor.move_down"),
        dataset: { fcDown: String(idx) },
        onclick: () => {
          entries = moveFallbackEntry(entries, idx, idx + 1);
          showError("");
          renderList();
        },
      }, icon("arrowDown", "sm"));

      const delBtn = h("button", {
        class: "icon-btn sm danger",
        type: "button",
        disabled,
        title: t("plugins.fallback_chain.editor.delete_step"),
        "aria-label": t("plugins.fallback_chain.editor.delete_step"),
        dataset: { fcDelete: String(idx) },
        onclick: () => {
          entries = removeFallbackEntry(entries, idx);
          showError("");
          renderList();
        },
      }, icon("trash", "sm"));

      const platformSel = h("select", {
        class: "select sm",
        disabled,
        "aria-label": t("plugins.fallback_chain.editor.field_platform"),
        dataset: { fcField: "platform" },
      });
      populatePlatformSelect(platformSel, entry.platform, platformChoices);

      const modelList = h("datalist", { id: modelListId, dataset: { fcModelList: "1" } });
      const modelInput = h("input", {
        class: "input sm",
        type: "text",
        value: entry.model || "",
        list: modelListId,
        disabled,
        placeholder: t("plugins.fallback_chain.editor.field_model_placeholder"),
        "aria-label": t("plugins.fallback_chain.editor.field_model"),
        dataset: { fcField: "model" },
      });

      const effortValues = [...FALLBACK_EFFORTS];
      if (entry.effort && !effortValues.includes(entry.effort)) effortValues.push(entry.effort);
      const effortSel = h("select", {
        class: "select sm",
        disabled,
        "aria-label": t("plugins.fallback_chain.editor.field_effort"),
        dataset: { fcField: "effort" },
      }, ...effortValues.map((val) => h("option", { value: val, selected: (entry.effort || "") === val }, effortLabel(val))));

      const accountList = h("datalist", { id: accountListId, dataset: { fcAccountList: "1" } });
      const accountInput = h("input", {
        class: "input sm",
        type: "text",
        value: entry.model_account || "",
        list: accountListId,
        disabled,
        placeholder: t("plugins.fallback_chain.editor.field_account_placeholder"),
        "aria-label": t("plugins.fallback_chain.editor.field_account"),
        dataset: { fcField: "model_account" },
      });

      const accessValues = [...FALLBACK_ACCESS_MODES];
      if (entry.access_mode && !accessValues.includes(entry.access_mode)) accessValues.push(entry.access_mode);
      const accessSel = h("select", {
        class: "select sm",
        disabled,
        "aria-label": t("plugins.fallback_chain.editor.field_access_mode"),
        dataset: { fcField: "access_mode" },
      }, ...accessValues.map((val) => h("option", { value: val, selected: (entry.access_mode || "") === val }, accessLabel(val))));

      const card = h("article", {
        class: `fc-step-card${highlightedIndex === idx ? " is-invalid" : ""}`,
        dataset: { fcStep: String(idx) },
      });

      const onFieldUpdate = (field, nextVal) => {
        entries[idx] = { ...entries[idx], [field]: nextVal };
        summaryEl.textContent = summarizeFallbackEntry(entries[idx]);
        if (highlightedIndex === idx) showError("");
        if (field === "platform") refreshCardDatalists(card, nextVal);
        refreshMeta();
      };

      platformSel.addEventListener("change", () => onFieldUpdate("platform", platformSel.value));
      modelInput.addEventListener("input", () => onFieldUpdate("model", modelInput.value));
      effortSel.addEventListener("change", () => onFieldUpdate("effort", effortSel.value));
      accountInput.addEventListener("input", () => onFieldUpdate("model_account", accountInput.value));
      accessSel.addEventListener("change", () => onFieldUpdate("access_mode", accessSel.value));

      // Drag-and-drop reorder scoped to the grip handle so text selection inside inputs always works.
      handleEl.addEventListener("pointerdown", () => { if (!disabled) card.draggable = true; });
      handleEl.addEventListener("pointerup", () => { card.draggable = false; });
      card.addEventListener("dragstart", (event) => {
        if (disabled || !card.draggable) { event.preventDefault(); return; }
        dragFromIndex = idx;
        card.classList.add("is-dragging");
        if (event.dataTransfer) {
          event.dataTransfer.effectAllowed = "move";
          event.dataTransfer.setData("text/plain", String(idx));
        }
      });
      card.addEventListener("dragover", (event) => {
        if (disabled || dragFromIndex === -1 || dragFromIndex === idx) return;
        event.preventDefault();
        if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
        card.classList.add("is-drag-over");
      });
      card.addEventListener("dragleave", (event) => {
        if (!card.contains(event.relatedTarget)) card.classList.remove("is-drag-over");
      });
      card.addEventListener("drop", (event) => {
        if (disabled) return;
        event.preventDefault();
        card.classList.remove("is-drag-over");
        const transferred = Number(event.dataTransfer?.getData("text/plain"));
        const from = dragFromIndex >= 0 ? dragFromIndex : (Number.isFinite(transferred) ? transferred : -1);
        dragFromIndex = -1;
        if (from >= 0 && from !== idx) {
          entries = moveFallbackEntry(entries, from, idx);
          showError("");
          renderList();
        }
      });
      card.addEventListener("dragend", () => {
        dragFromIndex = -1;
        card.draggable = false;
        listEl.querySelectorAll(".fc-step-card").forEach((el) => {
          el.classList.remove("is-dragging", "is-drag-over");
        });
      });

      card.append(
        h("div", { class: "fc-step-head" },
          handleEl,
          h("span", { class: "fc-step-rank t-tabular" }, `#${idx + 1}`),
          summaryEl,
          h("div", { class: "fc-step-actions" }, upBtn, downBtn, delBtn)),
        h("div", { class: "fc-step-grid" },
          h("label", { class: "fc-field" },
            h("span", { class: "fc-field-label" }, t("plugins.fallback_chain.editor.field_platform")),
            platformSel),
          h("label", { class: "fc-field" },
            h("span", { class: "fc-field-label" }, t("plugins.fallback_chain.editor.field_model")),
            modelInput,
            modelList),
          h("label", { class: "fc-field" },
            h("span", { class: "fc-field-label" }, t("plugins.fallback_chain.editor.field_effort")),
            effortSel),
          h("label", { class: "fc-field" },
            h("span", { class: "fc-field-label" }, t("plugins.fallback_chain.editor.field_account")),
            accountInput,
            accountList),
          h("label", { class: "fc-field fc-field-wide" },
            h("span", { class: "fc-field-label" }, t("plugins.fallback_chain.editor.field_access_mode")),
            accessSel)),
      );
      refreshCardDatalists(card, entry.platform);
      listEl.appendChild(card);

      if (focusIndex === idx) {
        setTimeout(() => {
          card.scrollIntoView?.({ block: "nearest", behavior: "smooth" });
          modelInput.focus?.();
        }, 16);
      }
    });
    refreshMeta();
  };

  addBtn.addEventListener("click", () => {
    if (disabled || entries.length >= FALLBACK_CHAIN_MAX_ITEMS) return;
    const defaultPlatform = getPlatforms().find((p) => p.id !== "shell")?.id || "codex";
    entries = [...entries, emptyFallbackEntry(defaultPlatform)];
    showError("");
    renderList(entries.length - 1);
  });

  rawArea.addEventListener("input", () => {
    rawDirty = true;
    const check = inspectRawText(rawArea.value);
    if (!check.ok) {
      rawErrorEl.textContent = check.error;
      rawErrorEl.hidden = false;
      setRawStatus(t("plugins.fallback_chain.editor.invalid_badge"), "bad");
    } else {
      rawErrorEl.textContent = "";
      rawErrorEl.hidden = true;
      setRawStatus(t("plugins.fallback_chain.editor.raw_json_dirty"), "warn");
    }
  });

  rawFormatBtn.addEventListener("click", () => {
    const parsed = parseEditableFallbackChain(rawArea.value);
    if (parsed.error) {
      rawErrorEl.textContent = formatError(parsed.errorKey, parsed.errorParams);
      rawErrorEl.hidden = false;
      return;
    }
    rawArea.value = formatFallbackChainJson(parsed.entries);
    rawErrorEl.hidden = true;
    rawErrorEl.textContent = "";
  });

  rawApplyBtn.addEventListener("click", () => {
    const check = inspectRawText(rawArea.value);
    if (!check.ok) {
      rawErrorEl.textContent = check.error;
      rawErrorEl.hidden = false;
      setRawStatus(t("plugins.fallback_chain.editor.invalid_badge"), "bad");
      return;
    }
    entries = check.entries.map((item) => ({ ...item }));
    rawDirty = false;
    rawErrorEl.textContent = "";
    rawErrorEl.hidden = true;
    showError("");
    renderList();
    setRawStatus(t("plugins.fallback_chain.editor.raw_json_applied"), "ok");
  });

  const body = h("div", { class: "fc-modal", dataset: { fcModal: "1" } },
    h("div", { class: "fc-modal-meta" },
      h("div", { class: "fc-modal-pills" }, countPill, runePill),
      h("div", { class: "fc-safety-note" },
        icon("shield", "sm"),
        h("span", null, t("plugins.fallback_chain.editor.safety_note")))),
    errorBanner,
    listEl,
    h("div", { class: "fc-add-row" }, addBtn),
    rawDetails);

  renderList();
  if (parsedInitial.error) {
    const msg = formatError(parsedInitial.errorKey, parsedInitial.errorParams);
    showError(msg);
    rawErrorEl.textContent = msg;
    rawErrorEl.hidden = false;
    setRawStatus(t("plugins.fallback_chain.editor.corrupted_badge"), "bad");
  } else {
    const initCheck = validateFallbackChainEntries(entries);
    if (!initCheck.ok) {
      showError(formatError(initCheck.errorKey, initCheck.errorParams), initCheck.errorIndex);
    }
  }

  const actions = [
    { spacer: true },
    { label: t("plugins.fallback_chain.editor.cancel"), ghost: true },
    {
      label: t("plugins.fallback_chain.editor.save"),
      primary: true,
      disabled,
      close: false,
      onClick: async (_event, close) => {
        if (rawDirty) {
          const check = inspectRawText(rawArea.value);
          if (!check.ok) {
            rawDetails.open = true;
            rawErrorEl.textContent = check.error;
            rawErrorEl.hidden = false;
            setRawStatus(t("plugins.fallback_chain.editor.invalid_badge"), "bad");
            showError(check.error);
            return false;
          }
          entries = check.entries.map((item) => ({ ...item }));
          rawDirty = false;
          renderList();
        }
        const validated = validateFallbackChainEntries(entries);
        if (!validated.ok) {
          showError(formatError(validated.errorKey, validated.errorParams), validated.errorIndex);
          return false;
        }
        showError("");
        try {
          await onSave?.(validated.json);
        } catch (err) {
          showError(err?.message || t("plugins.fallback_chain.err.invalid_json"));
          return false;
        }
        close(true);
        return true;
      },
    },
  ];

  const dialog = openModal({
    title: t("plugins.fallback_chain.editor.modal_title"),
    body,
    actions,
    wide: true,
    onClose: () => { disposed = true; },
  });
  dialog?.modal?.classList?.add("fc-modal-dialog");

  // Hydrate dynamic provider/model/account lists in background without blocking modal paint.
  if (typeof api?.providers === "function" || typeof api?.modelAccounts === "function") {
    const provTask = typeof api?.providers === "function"
      ? Promise.resolve().then(() => api.providers())
      : Promise.reject(new Error("no providers api"));
    const acctTask = typeof api?.modelAccounts === "function"
      ? Promise.resolve().then(() => api.modelAccounts())
      : Promise.reject(new Error("no model accounts api"));
    Promise.allSettled([provTask, acctTask]).then(([provRes, acctRes]) => {
      if (disposed) return;
      if (provRes.status === "fulfilled" && provRes.value) providersPayload = provRes.value;
      if (acctRes.status === "fulfilled" && acctRes.value) accountsPayload = acctRes.value;
      syncAllPlatformSelects();
    });
  }

  return dialog;
}

/**
 * Inline summary control mounted inside Settings > Plugins > Fallback Chain.
 * Displays item count pill, first-3 ordered preview chips, warning pill on
 * invalid/corrupted JSON, and the button that opens the floating modal editor.
 */
export function renderFallbackChainSummaryControl({
  value = "[]",
  onSave = null,
  disabled = false,
  label = "",
} = {}) {
  let currentValue = typeof value === "string" ? value : String(value ?? "[]");
  const root = h("div", { class: "fc-summary", dataset: { fcSummaryControl: "1" } });

  const openEditor = () => {
    if (disabled) return;
    openFallbackChainModal({
      value: currentValue,
      disabled,
      label,
      onSave: async (nextJson) => {
        await onSave?.(nextJson);
        currentValue = nextJson;
        paint();
      },
    });
  };

  const paint = () => {
    clear(root);
    const parsed = parseEditableFallbackChain(currentValue);
    const validated = parsed.error ? null : validateFallbackChainEntries(parsed.entries);
    const hasParseErr = Boolean(parsed.error);
    const hasValErr = Boolean(validated && !validated.ok);

    const pills = [];
    if (hasParseErr) {
      pills.push(h("span", { class: "pill bad", dataset: { fcWarn: "1" } },
        icon("alert", "sm"),
        t("plugins.fallback_chain.editor.corrupted_badge")));
    } else if (hasValErr) {
      pills.push(h("span", { class: "pill warn", dataset: { fcWarn: "1" } },
        icon("alert", "sm"),
        t("plugins.fallback_chain.editor.invalid_badge")));
    }
    const count = parsed.entries.length;
    pills.push(h("span", { class: "pill t-tabular", dataset: { fcSummaryCount: "1" } },
      count > 0 || hasParseErr
        ? t("plugins.fallback_chain.editor.count_badge", { n: count, max: FALLBACK_CHAIN_MAX_ITEMS })
        : t("plugins.fallback_chain.editor.empty_badge")));

    const editBtn = h("button", {
      class: "btn sm fc-open-btn",
      type: "button",
      disabled,
      dataset: { fcOpen: "1" },
      onclick: openEditor,
    }, icon("edit", "sm"), t("plugins.fallback_chain.editor.open"));

    const top = h("div", { class: "fc-summary-top" },
      h("div", { class: "fc-summary-pills" }, ...pills),
      editBtn);

    const preview = h("div", { class: "fc-summary-chips", dataset: { fcPreview: "1" } });
    if (hasParseErr) {
      preview.appendChild(h("span", { class: "fc-summary-error" }, formatError(parsed.errorKey, parsed.errorParams)));
    } else if (hasValErr) {
      preview.appendChild(h("span", { class: "fc-summary-error" }, formatError(validated.errorKey, validated.errorParams)));
    } else if (count === 0) {
      preview.appendChild(h("span", { class: "muted fc-summary-empty" }, t("plugins.fallback_chain.editor.empty_summary")));
    } else {
      const shown = parsed.entries.slice(0, 3);
      shown.forEach((entry, idx) => {
        const chip = h("span", { class: "fc-preview-chip" },
          h("span", { class: "fc-preview-rank t-tabular" }, `#${idx + 1}`),
          h("span", { class: "fc-preview-text" }, summarizeFallbackEntry(entry)));
        if (idx > 0) {
          preview.appendChild(h("span", { class: "fc-preview-item" },
            h("span", { class: "fc-chip-arrow", "aria-hidden": "true" }, "→"),
            chip));
        } else {
          preview.appendChild(chip);
        }
      });
      if (count > 3) {
        preview.appendChild(h("span", { class: "pill t-tabular" },
          t("plugins.fallback_chain.editor.more_chip", { n: count - 3 })));
      }
    }

    root.append(top, preview);
  };

  paint();
  return root;
}
