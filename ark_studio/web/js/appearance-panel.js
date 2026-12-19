// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h } from "./dom.js";
import { t, getLang } from "./i18n.js";
import { icon } from "./icons.js";
import { displayPrefs, setDisplayPrefs } from "./appearance.js";
import { applyThemePref, themePref } from "./profile.js";
import { getUiMode, setUiMode } from "./ui-mode.js";

// Theme preference values; the visible option labels are profile.theme_<mode>.
const THEME_MODES = ["system", "light", "dark"];
const UI_MODE_OPTIONS = ["simple", "full"]; // i18n-ignore: mode ids, labels from t()

export function appearancePanel(user = "local", { onChangeLanguage = null, askSwitch = (run) => run() } = {}) {
  const prefs = displayPrefs();
  let currentUiMode = getUiMode(user);
  const modeButtons = [];
  const syncModeButtons = () => {
    for (const btn of modeButtons) {
      const on = btn.dataset.uiModeOption === currentUiMode;
      btn.classList.toggle("is-on", on);
      btn.setAttribute("aria-pressed", String(on));
    }
  };
  const modePicker = h("div", { class: "ui-mode-settings", "data-ui-mode-settings": "", "data-ui-target": "settings.personal.ui_mode" },
    h("div", { class: "ui-mode-settings-head" },
      h("span", { class: "row tight" },
        h("span", { class: "physics-name" }, t("ui_mode.pick_title")),
        h("span", {
          class: "pill scope-badge local-only",
          "data-on-device": "",
          "data-ui-mode-device-badge": "1",
          title: t("ui_mode.device_only_hint"),
        }, icon("monitor", "sm"), t("settings.on_device.saved"))),
      h("span", { class: "muted small" }, t("ui_mode.settings_hint"))),
    h("div", { class: "ui-mode-settings-grid", role: "group", "aria-label": t("ui_mode.pick_title") },
      ...UI_MODE_OPTIONS.map((mode) => {
        const btn = h("button", {
          class: `ui-mode-settings-card${currentUiMode === mode ? " is-on" : ""}`,
          type: "button",
          dataset: { uiModeOption: mode },
          "aria-pressed": String(currentUiMode === mode),
          onclick: () => {
            if (currentUiMode === mode) return;
            askSwitch(() => { currentUiMode = setUiMode(mode, user); syncModeButtons(); });
          },
        },
          h("div", { class: "ui-mode-settings-title" },
            h("strong", null, t(`ui_mode.${mode}.title`)),
            h("span", { class: "ui-mode-settings-tag" }, t(`ui_mode.${mode}.tag`))),
          h("p", { class: "muted small" }, t(`ui_mode.${mode}.desc`)));
        modeButtons.push(btn);
        return btn;
      })));
  const lang = h("select", { class: "input", "data-display-lang": "", "aria-label": t("profile.language") },
    h("option", { value: "en", selected: getLang() === "en" }, t("profile.lang_en")),
    h("option", { value: "zh", selected: getLang() === "zh" }, t("profile.lang_zh")));
  lang.addEventListener("change", () => {
    const next = lang.value;
    askSwitch(() => {
      window.dispatchEvent(new CustomEvent("ark:pref-change", { detail: { lang: next } }));
      onChangeLanguage?.(next);
    }, () => { lang.value = getLang(); });
  });
  const theme = h("select", { class: "input", "data-theme-pref": "", "aria-label": t("profile.theme") },
    ...THEME_MODES.map(mode => h("option", {
      value: mode, selected: themePref() === mode,
    }, t(`profile.theme_${mode}`))));
  theme.addEventListener("change", () => {
    applyThemePref(theme.value);
    window.dispatchEvent(new CustomEvent("ark:pref-change", { detail: { theme: theme.value } }));
    window.dispatchEvent(new CustomEvent("ark:theme-applied"));
  });
  const high = h("input", { type: "checkbox", checked: prefs.high_contrast,
    onchange: () => setDisplayPrefs({ high_contrast: high.checked }) });
  const soft = h("input", { type: "checkbox", checked: prefs.dark_soft,
    onchange: () => setDisplayPrefs({ dark_soft: soft.checked }) });
  const value = h("output", { class: "mono", for: "appearance-font-scale" }, `${Math.round(prefs.font_scale * 100)}%`);
  const range = h("input", { id: "appearance-font-scale", type: "range", min: 100, max: 150, step: 5,
    value: Math.round(prefs.font_scale * 100), "aria-label": t("settings.display.font_scale"),
    oninput: () => {
      value.value = `${range.value}%`;
      setDisplayPrefs({ font_scale: Number(range.value) / 100 });
    } });
  const reset = h("button", { class: "ghost-btn sm", type: "button", "data-display-reset": "",
    onclick: () => {
      high.checked = false; soft.checked = true; range.value = "100"; value.value = "100%";
      setDisplayPrefs({ font_scale: 1, high_contrast: false, dark_soft: true });
    } }, icon("refresh", "sm"), t("action.reset"));
  // One row per setting: name left, control right; on/off settings put the
  // box before the name.
  return h("section", { class: "panel settings-panel", "data-display-settings": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.display.title")),
      h("div", { class: "panel-head-actions" }, reset)),
    modePicker,
    h("div", { class: "settings-list" },
      h("div", { class: "settings-row" },
        h("div", { class: "settings-row-main" },
          h("label", { class: "settings-row-title" }, t("profile.language"))),
        h("div", { class: "settings-row-control" }, lang)),
      h("div", { class: "settings-row" },
        h("div", { class: "settings-row-main" },
          h("label", { class: "settings-row-title" }, t("profile.theme"))),
        h("div", { class: "settings-row-control" }, theme)),
      h("label", { class: "settings-toggle-row" }, high,
        h("div", { class: "settings-toggle-copy" },
          h("span", { class: "settings-toggle-title" }, t("settings.display.high_contrast")))),
      h("label", { class: "settings-toggle-row", title: t("settings.display.dark_soft_hint") }, soft,
        h("div", { class: "settings-toggle-copy" },
          h("span", { class: "settings-toggle-title" }, t("settings.display.dark_soft")),
          h("span", { class: "settings-toggle-desc" }, t("settings.display.dark_soft_hint")))),
      h("div", { class: "display-scale" },
        h("label", { class: "settings-row-title", for: "appearance-font-scale" }, t("settings.display.font_scale")), range, value)),
    h("div", { class: "display-sample" },
      h("strong", null, t("settings.display.sample")),
      h("span", { class: "sub" }, t("settings.palette.muted")),
      h("span", { class: "muted" }, t("settings.palette.line"))));
}
