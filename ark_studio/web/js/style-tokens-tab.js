// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Tab 2 (Shape & Feel structural tokens) inside unified Style Design panel (T-0723 Phase 4, D-0587).

import { h } from "./dom.js";
import { t } from "./i18n.js";
import {
  DARK_SOFT_MODES,
  DENSITIES,
  FONT_PRESET_IDS,
  RADIUS_SCALES,
  SHADOW_STYLES,
} from "./style-tokens-model.js";
import { resolveStyleTokens } from "./style-presets.js";

/**
 * Create Tab 2 (Typography, Corners, Border Width, Shadows, Density, Motion, Blur, Dark Soft).
 */
export function createStyleTokensTab({ getDraft, onChange } = {}) {
  const resolvedNow = () => resolveStyleTokens(getDraft());

  const makeSegmented = (options, labelPrefix, getVal, onPick, dataAttr) => {
    const btns = new Map();
    const wrap = h("div", { class: "style-segmented", role: "group" },
      ...options.map((opt) => {
        const b = h("button", {
          type: "button",
          [dataAttr]: opt,
          onclick: () => {
            onPick(opt);
            sync();
            onChange?.();
          },
        }, t(`${labelPrefix}.${opt}`));
        btns.set(opt, b);
        return b;
      }));
    const sync = () => {
      const cur = getVal();
      for (const [opt, b] of btns) {
        const on = opt === cur;
        b.classList.toggle("is-on", on);
        b.setAttribute("aria-pressed", String(on));
      }
    };
    return { el: wrap, sync };
  };

  const fontSelect = h("select", { class: "input", "data-style-font": "1", "aria-label": t("style.tokens.font") },
    ...FONT_PRESET_IDS.map((id) => h("option", { value: id }, t(`style.font.${id}`))));
  fontSelect.addEventListener("change", () => {
    getDraft().tokens.font_preset = fontSelect.value;
    onChange?.();
  });

  const shadowSelect = h("select", { class: "input", "data-style-shadow": "1", "aria-label": t("style.tokens.shadow") },
    ...SHADOW_STYLES.map((id) => h("option", { value: id }, t(`style.shadow.${id}`))));
  shadowSelect.addEventListener("change", () => {
    getDraft().tokens.shadow_style = shadowSelect.value;
    onChange?.();
  });

  const makeRange = ({ min, max, step, label, format, dataAttr, getVal, onVal }) => {
    const out = h("span", { class: "style-control-val" });
    const input = h("input", { type: "range", min, max, step, [dataAttr]: "1", "aria-label": label });
    input.addEventListener("input", () => {
      const v = Number(input.value);
      out.textContent = format(v);
      onVal(v);
      onChange?.();
    });
    const sync = () => {
      const v = getVal();
      input.value = String(v);
      out.textContent = format(v);
    };
    const el = h("div", { class: "style-control-field" },
      h("div", { class: "style-control-head" }, h("span", null, label), out),
      input);
    return { el, sync };
  };

  const radiusSeg = makeSegmented(RADIUS_SCALES, "style.radius", () => resolvedNow().radius_scale, (v) => { getDraft().tokens.radius_scale = v; }, "data-style-radius");
  const densitySeg = makeSegmented(DENSITIES, "style.density", () => resolvedNow().density, (v) => { getDraft().tokens.density = v; }, "data-style-density");
  const darkSoftSeg = makeSegmented(DARK_SOFT_MODES, "style.dark_soft", () => getDraft().dark_soft_mode || "inherit", (v) => { getDraft().dark_soft_mode = v; }, "data-style-dark-soft");
  const typeScaleRange = makeRange({
    min: 0.92, max: 1.12, step: 0.02, label: t("style.tokens.type_scale"),
    format: (v) => `${Math.round(v * 100)}%`, dataAttr: "data-style-type-scale",
    getVal: () => resolvedNow().type_scale, onVal: (v) => { getDraft().tokens.type_scale = v; },
  });
  const borderRange = makeRange({
    min: 0.5, max: 2.5, step: 0.5, label: t("style.tokens.border_width"),
    format: (v) => `${v}px`, dataAttr: "data-style-border-width",
    getVal: () => resolvedNow().border_width, onVal: (v) => { getDraft().tokens.border_width = v; },
  });
  const motionRange = makeRange({
    min: 0, max: 1.5, step: 0.1, label: t("style.tokens.motion_scale"),
    format: (v) => (v === 0 ? t("style.motion.off") : `${v.toFixed(1)}x`), dataAttr: "data-style-motion",
    getVal: () => resolvedNow().motion_scale, onVal: (v) => { getDraft().tokens.motion_scale = v; },
  });
  const blurRange = makeRange({
    min: 0, max: 20, step: 2, label: t("style.tokens.surface_blur"),
    format: (v) => (v === 0 ? t("style.blur.off") : `${v}px`), dataAttr: "data-style-blur",
    getVal: () => resolvedNow().surface_blur, onVal: (v) => { getDraft().tokens.surface_blur = v; },
  });

  const el = h("div", { class: "style-controls-grid", "data-style-tokens": "1" },
    h("div", { class: "style-control-field" },
      h("div", { class: "style-control-head" }, h("span", null, t("style.tokens.font"))),
      fontSelect),
    typeScaleRange.el,
    h("div", { class: "style-control-field" },
      h("div", { class: "style-control-head" }, h("span", null, t("style.tokens.radius"))),
      radiusSeg.el),
    borderRange.el,
    h("div", { class: "style-control-field" },
      h("div", { class: "style-control-head" }, h("span", null, t("style.tokens.shadow"))),
      shadowSelect),
    h("div", { class: "style-control-field" },
      h("div", { class: "style-control-head" }, h("span", null, t("style.tokens.density"))),
      densitySeg.el),
    motionRange.el,
    blurRange.el,
    h("div", { class: "style-control-field" },
      h("div", { class: "style-control-head" }, h("span", null, t("style.tokens.dark_soft_mode"))),
      darkSoftSeg.el));

  const sync = () => {
    const res = resolvedNow();
    fontSelect.value = res.font_preset || "system";
    shadowSelect.value = res.shadow_style || "subtle";
    radiusSeg.sync();
    densitySeg.sync();
    darkSoftSeg.sync();
    typeScaleRange.sync();
    borderRange.sync();
    motionRange.sync();
    blurRange.sync();
  };

  sync();
  return { el, sync };
}
