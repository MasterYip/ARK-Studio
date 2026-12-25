// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Home summary helpers (extracted from overview.js so the Home layout wiring
// fits the file's line budget): the 14-day trend card in the pulse panel.
import { h, fmtDate } from "../dom.js";
import { t, getLang } from "../i18n.js";
import { icon } from "../icons.js";

function mapWith(ctx, filters) {
  ctx.navigate("map", null, filters);
}

function count(n) {
  return Number(n || 0).toLocaleString(getLang() === "zh" ? "zh-CN" : "en-US");
}

export function kpiTile({ key, ic, value, delta, worse, tone = "", sub = "", label = "", onclick }) {
  let cls = "flat";
  let text = null;
  if (delta != null) {
    if (delta > 0) cls = worse ? "worse" : "up";
    else if (delta < 0) cls = worse ? "better" : "down";
    text = h("span", { title: delta === 0 ? t("home.delta_same") : t("home.delta_title", { d: signed(delta) }) },
      h("b", null, delta === 0 ? "±0" : signed(delta)), h("span", { class: "ov-kpi-dl" }, ` ${t("home.vs_last_week")}`));
  }
  const name = label || t(`home.kpi.${key}`);
  return h("button", {
    class: `stat ov-kpi ${tone}`.trim(), type: "button", dataset: { kpi: key, count: String(value ?? 0) }, onclick,
    title: t("home.kpi_title", { label: name }),
  },
    h("span", { class: "k ov-kpi-k" }, icon(ic, "sm"), name),
    h("span", { class: "v ov-kpi-v" }, count(value)),
    text ? h("span", { class: `d ov-kpi-d ${cls}` }, text) : h("span", { class: "d ov-kpi-d" }, sub));
}

function signed(n) {
  return `${n > 0 ? "+" : "−"}${Math.abs(n)}`;
}

// M7: everything on this card is the same 14 days: the bars, the two
// totals and the Map filter it opens.
export function trend(ctx, ov) {
  const days = ov.days || [];
  const max = Math.max(1, ...days.map((d) => Math.max(d.created, d.completed)));
  const totalCreated = days.reduce((s, d) => s + d.created, 0);
  const totalDone = days.reduce((s, d) => s + d.completed, 0);
  const bars = h("div", {
    class: "ov-bars", role: "img",
    "aria-label": t("home.trend_aria", { c: totalCreated, d: totalDone }),
  }, days.map((d) => h("div", {
    class: "ov-day", title: t("home.day_tip", { date: fmtDate(d.date), c: d.created, d: d.completed }),
    dataset: { date: d.date },
  },
    h("span", { class: "ov-bar created", style: { height: `${barPct(d.created, max)}%` } }),
    h("span", { class: "ov-bar done", style: { height: `${barPct(d.completed, max)}%` } }))));
  const first = days[0]?.date;
  const last = days[days.length - 1]?.date;
  return h("button", {
    class: "ov-trend", type: "button", dataset: { kpi: "trend" },
    title: t("home.trend_title_14"),
    onclick: () => mapWith(ctx, { timeMode: "recent", recentDays: 14 }),
  },
    h("div", { class: "ov-trend-head" },
      h("span", { class: "ov-kpi-k" }, t("home.trend")),
      h("span", { class: "ov-legend" },
        h("span", { class: "ov-key created" }), t("home.created"),
        h("b", { dataset: { total: "created" } }, count(totalCreated)),
        h("span", { class: "ov-key done" }), t("home.completed"),
        h("b", { dataset: { total: "done" } }, count(totalDone)))),
    bars,
    h("div", { class: "ov-axis" }, h("span", null, first ? fmtDate(first) : ""), h("span", null, t("home.today"))));
}

function barPct(value, max) {
  if (!value) return 0;
  return Math.max(8, Math.round((value / max) * 100));
}
