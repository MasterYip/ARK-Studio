// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings > Plugins sub-view (`#/settings/plugins/<pluginId>`) and unified
// declarative config form (T-1066 / D-0911, VS Code Settings Sync model).

import { h } from "./dom.js";
import { t, hasKey } from "./i18n.js";
import { icon } from "./icons.js";
import { toast, confirmDialog } from "./components.js";
import { PLUGIN_PERMISSIONS, confirmMode } from "./view-plugins.js";
import { setPluginConfigValue, clearPluginConfig } from "./plugin-core.js";
import {
  PLUGIN_CONFIG_CHANGED,
  canonicalPluginId,
  isDefaultConfigValue,
  readPluginConfigOverrides,
  resetPluginConfig,
  resolvePluginConfig,
  writePluginConfigOverride,
} from "./plugin-configs.js";
import { syncedToAccount } from "./profile.js";
import { renderFallbackChainSummaryControl } from "./fallback-chain-editor.js";

function propLabel(key, prop) {
  if (prop?.labelKey && hasKey(prop.labelKey)) return t(prop.labelKey);
  return prop?.label || key;
}

function propDescription(prop) {
  if (prop?.descriptionKey && hasKey(prop.descriptionKey)) return t(prop.descriptionKey);
  return prop?.description || "";
}

function propPlaceholder(prop) {
  if (prop?.placeholderKey && hasKey(prop.placeholderKey)) return t(prop.placeholderKey);
  return prop?.placeholder || "";
}

function optionText(opt, prop) {
  if (opt && typeof opt === "object") {
    if (opt.labelKey && hasKey(opt.labelKey)) return t(opt.labelKey);
    if (opt.label !== undefined) return String(opt.label);
    return String(opt.value ?? "");
  }
  const s = String(opt ?? "");
  if (prop?.optionLabelPrefix && hasKey(`${prop.optionLabelPrefix}${s}`)) {
    return t(`${prop.optionLabelPrefix}${s}`);
  }
  return s;
}

function emitConfigChanged(pluginId, key, value, all, overrides, scope) {
  if (typeof window === "undefined" || typeof CustomEvent !== "function") return;
  window.dispatchEvent(new CustomEvent(PLUGIN_CONFIG_CHANGED, {
    detail: { pluginId, key, value, all, overrides, scope },
  }));
}

function syncItemState(row, dot, modified) {
  row.classList.toggle("is-modified", modified);
  if (dot) dot.hidden = !modified;
}

/**
 * Unified declarative config form supporting:
 * `boolean`, `number`, `string`, `enum`, `select`, `slider`.
 */
export function renderPluginConfigForm(pluginId, schema, {
  scope = "user",
  legacyMirror = false,
  onChange = null,
} = {}) {
  const props = schema?.properties;
  if (!props || !Object.keys(props).length) return null;
  const cid = canonicalPluginId(pluginId);
  const values = resolvePluginConfig(cid, schema, undefined, { scope });
  const rows = [];

  const commit = (key, rawVal, prop, row, dot) => {
    const res = writePluginConfigOverride(cid, key, rawVal, schema, undefined, { scope });
    if (!res) return;
    if (legacyMirror) setPluginConfigValue(pluginId, key, res.value, schema);
    syncItemState(row, dot, Object.hasOwn(prop || {}, "default") && !res.isDefault);
    emitConfigChanged(cid, key, res.value, res.resolved, res.overrides, scope);
    if (legacyMirror && cid !== pluginId) {
      emitConfigChanged(pluginId, key, res.value, res.resolved, res.overrides, scope);
    }
    onChange?.(res);
    toast(t("plugins.config_saved"), "ok");
    return res;
  };

  for (const [key, prop] of Object.entries(props)) {
    const label = propLabel(key, prop);
    const desc = propDescription(prop);
    const cur = values[key];
    const modified = Object.hasOwn(prop, "default") && !isDefaultConfigValue(prop, cur);
    const dot = h("span", {
      class: "plugin-cfg-override-dot",
      hidden: !modified,
      title: t("plugins.detail.modified"),
      "aria-label": t("plugins.detail.modified"),
    });
    const row = h("div", {
      class: `plugin-cfg-item${modified ? " is-modified" : ""}`,
      dataset: { configKey: key, configType: prop.type || "string", configScope: scope },
    });

    let control = null;
    if (prop.type === "boolean") {
      const cb = h("input", {
        type: "checkbox",
        checked: Boolean(cur),
        "aria-label": label,
        dataset: { configToggle: key },
      });
      cb.addEventListener("change", () => commit(key, cb.checked, prop, row, dot));
      control = h("label", { class: "plugin-toggle" }, cb, h("span", null, t("plugins.enabled")));
    } else if (prop.type === "select" || (prop.type === "enum" && Array.isArray(prop.enum))) {
      const list = prop.type === "select"
        ? (Array.isArray(prop.options) ? prop.options : (Array.isArray(prop.enum) ? prop.enum : []))
        : prop.enum;
      const sel = h("select", {
        class: "select sm",
        "aria-label": label,
        dataset: { configInput: key },
      }, ...list.map((opt) => {
        const val = opt && typeof opt === "object" && Object.hasOwn(opt, "value") ? opt.value : opt;
        return h("option", { value: String(val), selected: String(cur) === String(val) }, optionText(opt, prop));
      }));
      sel.addEventListener("change", () => commit(key, sel.value, prop, row, dot));
      control = sel;
    } else if (prop.type === "slider") {
      const min = Number.isFinite(Number(prop.min)) ? Number(prop.min) : 0;
      const max = Number.isFinite(Number(prop.max)) ? Number(prop.max) : 100;
      const step = Number.isFinite(Number(prop.step)) && Number(prop.step) > 0 ? Number(prop.step) : 1;
      const numCur = Number.isFinite(Number(cur)) ? Number(cur) : min;
      const readout = h("code", { class: "plugin-cfg-slider-val" }, String(numCur));
      const range = h("input", {
        class: "plugin-cfg-slider",
        type: "range",
        min: String(min),
        max: String(max),
        step: String(step),
        value: String(numCur),
        "aria-label": label,
        dataset: { configInput: key },
      });
      range.addEventListener("input", () => { readout.textContent = range.value; });
      range.addEventListener("change", () => {
        const val = Number(range.value);
        readout.textContent = String(val);
        commit(key, val, prop, row, dot);
      });
      control = h("div", { class: "plugin-cfg-slider-wrap" }, range, readout);
    } else if (prop.type === "number") {
      const attrs = {
        class: "input sm",
        type: "number",
        value: cur !== undefined ? String(cur) : "",
        "aria-label": label,
        dataset: { configInput: key },
      };
      if (Number.isFinite(Number(prop.min))) attrs.min = String(prop.min);
      if (Number.isFinite(Number(prop.max))) attrs.max = String(prop.max);
      attrs.step = Number.isFinite(Number(prop.step)) && Number(prop.step) > 0 ? String(prop.step) : "any";
      const input = h("input", attrs);
      let lastCommitted = cur;
      input.addEventListener("change", () => {
        if (String(input.value ?? "").trim() === "") {
          input.value = lastCommitted !== undefined ? String(lastCommitted) : "";
          return;
        }
        const res = commit(key, Number(input.value), prop, row, dot);
        if (res) {
          lastCommitted = res.value;
          input.value = String(res.value);
        }
      });
      control = input;
    } else if (prop.type === "fallback_chain") {
      control = renderFallbackChainSummaryControl({
        value: cur !== undefined ? String(cur) : "[]",
        label,
        onSave: (nextJson) => commit(key, nextJson, prop, row, dot),
      });
      row.classList.add("is-wide-control");
    } else if (prop.type === "textarea") {
      const area = h("textarea", {
        class: "input sm",
        rows: String(Number(prop.rows) > 0 ? Number(prop.rows) : 4),
        placeholder: propPlaceholder(prop),
        "aria-label": label,
        dataset: { configInput: key },
      }, cur !== undefined ? String(cur) : "");
      area.addEventListener("change", () => commit(key, area.value, prop, row, dot));
      control = area;
    } else {
      const input = h("input", {
        class: "input sm",
        type: "text",
        value: cur !== undefined ? String(cur) : "",
        placeholder: propPlaceholder(prop),
        "aria-label": label,
        dataset: { configInput: key },
      });
      input.addEventListener("change", () => commit(key, input.value, prop, row, dot));
      control = input;
    }

    row.append(
      h("div", { class: "plugin-cfg-line" },
        h("div", { class: "plugin-cfg-label-wrap" }, dot, h("span", { class: "plugin-cfg-label" }, label)),
        h("div", { class: "plugin-cfg-control" }, control)),
    );
    if (desc) row.append(h("div", { class: "plugin-cfg-help" }, desc));
    rows.push(row);
  }

  return h("div", {
    class: "plugin-cfg-form",
    dataset: { pluginConfig: cid, pluginScope: scope },
  }, ...rows);
}

function sourceBadgeLabel(source) {
  if (source === "official") return t("plugins.official_badge");
  if (source === "builtin") return t("plugins.builtin");
  return t("plugins.detail.source_user");
}

function renderPermissions(permissions) {
  const list = Array.isArray(permissions) ? permissions : [];
  if (!list.length) return h("p", { class: "muted" }, t("plugins.no_permissions"));
  const ordered = PLUGIN_PERMISSIONS.filter((p) => list.includes(p));
  const extra = list.filter((p) => !PLUGIN_PERMISSIONS.includes(p));
  return h("ul", { class: "plugin-permissions" },
    ...[...ordered, ...extra].map((permission) => {
      const known = PLUGIN_PERMISSIONS.includes(permission);
      const mode = known ? confirmMode(permission) : "none";
      return h("li", { dataset: { permission } },
        h("b", null, known ? t(`plugins.perm.${permission}`) : permission),
        mode === "none" ? null : h("span", { class: `pill plugin-confirm ${mode}` }, icon("shield", "sm"), t(`plugins.confirm.${mode}`)),
        known ? h("div", { class: "muted" }, t(`plugins.perm.${permission}.hint`)) : null);
    }));
}

/**
 * Full `#/settings/plugins/<pluginId>` detail sub-view with:
 * - Breadcrumb `Plugins / <name>`, Back button, Enable toggle, Reset defaults
 * - 3 clean sections: Basic info, Functional settings, Data & reset
 */
export function renderPluginDetailView({
  descriptor,
  onBack,
  onToggleEnabled,
  onRemove,
  onResetDone,
  scope = "user",
}) {
  const cid = canonicalPluginId(descriptor.id);
  const schema = descriptor.schema || null;
  const hasSchema = Boolean(schema?.properties && Object.keys(schema.properties).length);
  const isUser = descriptor.source === "user";
  const synced = syncedToAccount();

  const overrideCount = () => Object.keys(readPluginConfigOverrides(cid, undefined, { scope })).length;
  const countPill = h("span", { class: "pill", dataset: { pluginOverrideCount: cid } });
  const resetTopBtn = h("button", {
    class: "ghost-btn sm",
    type: "button",
    dataset: { pluginReset: cid },
  }, icon("refresh", "sm"), t("plugins.detail.reset_defaults"));
  const resetDataBtn = h("button", {
    class: "ghost-btn sm",
    type: "button",
    dataset: { pluginResetData: cid },
  }, icon("refresh", "sm"), t("plugins.detail.reset_defaults"));

  const syncOverrideUi = () => {
    const n = overrideCount();
    countPill.textContent = n ? t("plugins.detail.custom_count", { n }) : t("plugins.detail.all_defaults");
    resetTopBtn.disabled = n === 0;
    resetDataBtn.disabled = n === 0;
  };

  const handleReset = async () => {
    const n = overrideCount();
    if (!n) return;
    const ok = await confirmDialog(
      t("plugins.detail.reset_confirm", { name: descriptor.title }),
      { confirmLabel: t("plugins.detail.reset_defaults") },
    );
    if (!ok) return;
    const res = resetPluginConfig(cid, schema, undefined, { scope });
    if (isUser) clearPluginConfig(descriptor.rawId || descriptor.id);
    emitConfigChanged(cid, "", undefined, res.resolved, {}, scope);
    if (isUser && cid !== (descriptor.rawId || descriptor.id)) {
      emitConfigChanged(descriptor.rawId || descriptor.id, "", undefined, res.resolved, {}, scope);
    }
    toast(t("plugins.detail.reset_done", { name: descriptor.title }), "ok");
    onResetDone?.();
  };
  resetTopBtn.addEventListener("click", handleReset);
  resetDataBtn.addEventListener("click", handleReset);

  const toggleEl = descriptor.canToggle
    ? h("input", {
      type: "checkbox",
      checked: Boolean(descriptor.enabled),
      "aria-label": t("plugins.enabled"),
      "data-plugin-detail-toggle": cid,
      onchange: (event) => onToggleEnabled?.(event.target.checked),
    })
    : null;

  const formHost = h("div", { class: "plugin-detail-form-host" });
  if (hasSchema) {
    formHost.appendChild(renderPluginConfigForm(descriptor.rawId || cid, schema, {
      scope,
      legacyMirror: isUser,
      onChange: () => syncOverrideUi(),
    }));
  } else {
    formHost.appendChild(h("p", { class: "muted", style: { margin: 0 } }, t("plugins.detail.no_settings")));
  }

  syncOverrideUi();

  return h("div", { class: "plugin-subview", dataset: { pluginDetail: cid, pluginScope: scope } },
    h("div", { class: "plugin-subview-nav" },
      h("button", {
        class: "ghost-btn sm",
        type: "button",
        dataset: { pluginBack: "1" },
        onclick: () => onBack?.(),
      }, icon("arrowLeft", "sm"), t("plugins.detail.back")),
      h("nav", { class: "plugin-breadcrumb", "aria-label": t("plugins.detail.breadcrumb_aria") },
        h("button", {
          class: "plugin-breadcrumb-link",
          type: "button",
          onclick: () => onBack?.(),
        }, t("plugins.title")),
        h("span", { "aria-hidden": "true" }, "/"),
        h("span", { class: "plugin-breadcrumb-current" }, descriptor.title))),
    h("header", { class: "plugin-subview-head" },
      h("div", { class: "plugin-subview-identity" },
        icon(descriptor.iconName || "puzzle", "sm"),
        h("div", { class: "plugin-subview-titles" },
          h("div", { class: "plugin-subview-title-row" },
            h("h3", null, descriptor.title),
            descriptor.version ? h("span", { class: "pill" }, `v${descriptor.version}`) : null,
            h("span", { class: "pill" }, sourceBadgeLabel(descriptor.source))),
          descriptor.description ? h("div", { class: "muted" }, descriptor.description) : null)),
      h("div", { class: "plugin-subview-controls" },
        toggleEl ? h("label", { class: "plugin-toggle" }, toggleEl, h("span", null, t("plugins.enabled"))) : null,
        hasSchema ? resetTopBtn : null)),
    // Section 1: Basic info
    h("section", { class: "plugin-subview-section", dataset: { pluginSection: "info" } },
      h("div", { class: "plugin-subview-section-head" }, h("h4", null, t("plugins.detail.section_info"))),
      h("dl", { class: "plugin-info-grid" },
        h("div", { class: "plugin-info-cell" }, h("dt", null, t("plugins.detail.field_name")), h("dd", null, descriptor.title)),
        h("div", { class: "plugin-info-cell" }, h("dt", null, t("plugins.detail.field_id")), h("dd", null, h("code", null, cid))),
        h("div", { class: "plugin-info-cell" }, h("dt", null, t("plugins.detail.field_version")), h("dd", null, descriptor.version ? `v${descriptor.version}` : "—")),
        h("div", { class: "plugin-info-cell" }, h("dt", null, t("plugins.detail.field_source")), h("dd", null, sourceBadgeLabel(descriptor.source))),
        h("div", { class: "plugin-info-cell" }, h("dt", null, t("plugins.detail.field_location")), h("dd", null, descriptor.locationLabel || "—"))),
      h("div", { class: "plugin-info-perms" },
        h("span", { class: "plugin-info-perms-label" }, t("plugins.detail.field_permissions")),
        renderPermissions(descriptor.permissions))),
    // Section 2: Functional settings
    h("section", { class: "plugin-subview-section", dataset: { pluginSection: "settings" } },
      h("div", { class: "plugin-subview-section-head" },
        h("h4", null, t("plugins.detail.section_settings")),
        h("span", { class: "pill" }, t(synced ? "plugins.detail.sync_account" : "plugins.detail.sync_local"))),
      formHost),
    // Section 3: Data & reset
    h("section", { class: "plugin-subview-section", dataset: { pluginSection: "data" } },
      h("div", { class: "plugin-subview-section-head" },
        h("h4", null, t("plugins.detail.section_data")),
        countPill),
      h("p", { class: "muted", style: { margin: 0 } }, t("plugins.detail.data_note")),
      h("div", { class: "plugin-data-row" },
        h("span", { class: "muted" }, t(synced ? "plugins.detail.sync_account_hint" : "plugins.detail.sync_local_hint")),
        h("div", { class: "plugin-data-actions" },
          hasSchema ? resetDataBtn : null,
          isUser && onRemove ? h("button", {
            class: "ghost-btn danger sm",
            type: "button",
            dataset: { pluginRemove: cid },
            onclick: () => onRemove(),
          }, icon("trash", "sm"), t("plugins.remove")) : null))));
}

/** Shown when `#/settings/plugins/<pluginId>` does not match any known plugin. */
export function renderPluginNotFoundView({ pluginId, onBack }) {
  return h("div", { class: "plugin-subview", dataset: { pluginDetailMissing: pluginId } },
    h("div", { class: "plugin-subview-nav" },
      h("button", {
        class: "ghost-btn sm",
        type: "button",
        dataset: { pluginBack: "1" },
        onclick: () => onBack?.(),
      }, icon("arrowLeft", "sm"), t("plugins.detail.back"))),
    h("div", { class: "plugin-subview-section" },
      h("p", { class: "muted", style: { margin: 0 } }, t("plugins.detail.not_found", { id: pluginId }))));
}
