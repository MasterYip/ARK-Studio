// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Account-synced Token Curve preferences panel with live spiky-series SVG preview (T-1059).
import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { buildCurvePath, curveYAxisTicks } from "./home-widgets-model.js";
import {
  DEFAULT_TOKEN_CURVE_PREFS,
  TOKEN_CURVE_STYLES,
  TOKEN_CURVE_WINDOWS,
  TOKEN_CURVE_Y_SCALES,
  readTokenCurvePrefs,
  smoothCurveValues,
  writeTokenCurvePrefs,
} from "./token-curve-prefs.js";

const SVG_NS = "http://www.w3.org/2000/svg";
const PREVIEW_SPIKE = [2, 3, 1, 5, 3, 6, 2, 58, 4, 3, 9, 4, 2, 7, 3, 1];
const PREVIEW_BASE = [1, 2, 2, 3, 2, 3, 1, 4, 3, 2, 4, 2, 1, 3, 2, 1];

function svgEl(tag, attrs = {}, text = "") {
  const el = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v != null) el.setAttribute(k, String(v));
  }
  if (text) el.textContent = text;
  return el;
}

export function tokenCurveSettingsPanel() {
  let cur = readTokenCurvePrefs();
  const previewW = 560;
  const previewH = 112;
  const preview = svgEl("svg", {
    viewBox: `0 0 ${previewW} ${previewH}`,
    width: String(previewW),
    height: String(previewH),
    class: "hw-svg-chart",
    role: "img",
    "aria-label": t("settings.token_curve.preview"),
  });
  preview.style.width = "100%";
  preview.style.maxWidth = "100%";
  preview.style.height = `${previewH}px`;
  preview.style.display = "block";
  preview.style.borderRadius = "8px";
  preview.style.border = "1px solid var(--line-soft)";
  preview.style.background = "var(--lane)";

  const paintPreview = () => {
    clear(preview);
    const totalSeries = PREVIEW_SPIKE.map((v, i) => v + PREVIEW_BASE[i]);
    const plottedPeak = Math.max(
      1,
      ...smoothCurveValues(PREVIEW_SPIKE, cur.smoothing),
      ...smoothCurveValues(PREVIEW_BASE, cur.smoothing),
      ...(cur.show_total ? smoothCurveValues(totalSeries, cur.smoothing) : []),
    );
    const yScale = curveYAxisTicks(plottedPeak, { tight: true, yScale: cur.y_scale });
    const opts = {
      width: previewW, height: previewH, padLeft: 34, padRight: 10, padTop: 10, padBottom: 14,
      maxValue: yScale.scaleMax,
      smooth: cur.curve_style !== "linear",
      smoothing: cur.smoothing,
      yScale: cur.y_scale,
    };
    const bottom = previewH - 14;
    const innerH = previewH - 10 - 14;
    for (const tk of yScale.ticks) {
      const y = Number((bottom - tk.ratio * innerH).toFixed(1));
      preview.appendChild(svgEl("line", {
        x1: 34, y1: y, x2: previewW - 10, y2: y,
        stroke: "var(--line-soft)", "stroke-dasharray": tk.ratio > 0 ? "3 3" : null,
      }));
      preview.appendChild(svgEl("text", {
        x: 30, y, fill: "var(--mute)", "font-size": "9", "text-anchor": "end", "dominant-baseline": "middle",
      }, tk.label));
    }
    const p1 = buildCurvePath(PREVIEW_SPIKE, opts);
    const p2 = buildCurvePath(PREVIEW_BASE, opts);
    if (p2.area) preview.appendChild(svgEl("path", { d: p2.area, fill: "#22c55e", opacity: "0.10" }));
    if (p2.line) preview.appendChild(svgEl("path", { d: p2.line, fill: "none", stroke: "#22c55e", "stroke-width": "1.6" }));
    if (p1.line) preview.appendChild(svgEl("path", { d: p1.line, fill: "none", stroke: "#3b82f6", "stroke-width": "1.8" }));
    if (cur.show_total) {
      const tot = buildCurvePath(totalSeries, opts);
      if (tot.line) {
        preview.appendChild(svgEl("path", {
          d: tot.line, fill: "none", stroke: "var(--mute)", "stroke-width": "1.2", "stroke-dasharray": "4 3", opacity: "0.75",
        }));
      }
    }
  };

  const smoothVal = h("code", { style: { fontSize: "var(--fs-xs)" } }, cur.smoothing.toFixed(2));
  const smoothInput = h("input", {
    type: "range", min: "0", max: "0.95", step: "0.05", value: String(cur.smoothing),
    "data-token-curve-smoothing": "1",
    style: { width: "100%", margin: "8px 0 0" },
    oninput: () => {
      const val = Number(smoothInput.value);
      smoothVal.textContent = val.toFixed(2);
      cur = writeTokenCurvePrefs({ smoothing: val });
      paintPreview();
    },
  });
  const scaleSelect = h("select", {
    class: "select", "data-token-curve-yscale": "1",
    onchange: () => { cur = writeTokenCurvePrefs({ y_scale: scaleSelect.value }); paintPreview(); },
  }, ...TOKEN_CURVE_Y_SCALES.map((s) => h("option", { value: s, selected: cur.y_scale === s }, t(`settings.token_curve.y_scale.${s}`))));
  const styleSelect = h("select", {
    class: "select", "data-token-curve-style": "1",
    onchange: () => { cur = writeTokenCurvePrefs({ curve_style: styleSelect.value }); paintPreview(); },
  }, ...TOKEN_CURVE_STYLES.map((s) => h("option", { value: s, selected: cur.curve_style === s }, t(`settings.token_curve.style.${s}`))));
  const windowSelect = h("select", {
    class: "select", "data-token-curve-window": "1",
    onchange: () => { cur = writeTokenCurvePrefs({ default_window: windowSelect.value }); },
  }, ...TOKEN_CURVE_WINDOWS.map((w) => h("option", { value: w, selected: cur.default_window === w }, w)));
  const maxLinesSelect = h("select", {
    class: "select", "data-token-curve-maxlines": "1",
    onchange: () => { cur = writeTokenCurvePrefs({ max_lines: Number(maxLinesSelect.value) }); },
  }, ...[3, 4, 5, 6, 8, 10, 12].map((n) => h("option", { value: String(n), selected: cur.max_lines === n }, String(n))));
  const showTotalInput = h("input", {
    type: "checkbox", checked: cur.show_total, "data-token-curve-total": "1",
    onchange: () => { cur = writeTokenCurvePrefs({ show_total: showTotalInput.checked }); paintPreview(); },
  });
  const resetBtn = h("button", {
    class: "btn sm ghost", type: "button",
    onclick: () => {
      cur = writeTokenCurvePrefs({ ...DEFAULT_TOKEN_CURVE_PREFS });
      smoothInput.value = String(cur.smoothing);
      smoothVal.textContent = cur.smoothing.toFixed(2);
      scaleSelect.value = cur.y_scale;
      styleSelect.value = cur.curve_style;
      windowSelect.value = cur.default_window;
      maxLinesSelect.value = String(cur.max_lines);
      showTotalInput.checked = cur.show_total;
      paintPreview();
    },
  }, icon("refresh", "sm"), t("settings.token_curve.reset"));

  paintPreview();
  return h("section", { class: "panel settings-panel", "data-token-curve-settings": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.token_curve.title")), resetBtn),
    h("p", { class: "settings-lead" }, t("settings.token_curve.lead")),
    h("div", { style: { display: "flex", flexDirection: "column", gap: "10px" } },
      preview,
      h("div", { class: "settings-grid-3" },
        h("div", { class: "field" },
          h("label", null, t("settings.token_curve.smoothing"), " ", smoothVal),
          smoothInput),
        h("div", { class: "field" }, h("label", null, t("settings.token_curve.y_scale")), scaleSelect),
        h("div", { class: "field" }, h("label", null, t("settings.token_curve.style")), styleSelect)),
      h("div", { class: "settings-grid-3" },
        h("div", { class: "field" }, h("label", null, t("settings.token_curve.window")), windowSelect),
        h("div", { class: "field" }, h("label", null, t("settings.token_curve.max_lines")), maxLinesSelect),
        h("div", { class: "field", style: { justifyContent: "flex-end", paddingBottom: "8px" } },
          h("label", { style: { display: "inline-flex", alignItems: "center", gap: "6px", cursor: "pointer" } },
            showTotalInput, t("settings.token_curve.show_total"))))));
}
