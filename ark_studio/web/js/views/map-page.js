// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { viewToggle } from "../components.js";

/**
 * The map header and view selector used by the browser and the offline Android graph.
 * The browser shows the project's roadmap (`roadmap: true`) where the app opens its native list.
 */
export function mapPage(ctx, content, { roadmap = false, scopeEl = null, helpEl = null, countText = "", extraRight = null } = {}) {
  const S = ctx.S;
  const views = roadmap
    ? [["roadmap", t("graph.layout_roadmap"), "route"], ["graph", t("view.graph"), "graph"], ["gantt", t("view.gantt"), "gantt"]]
    : [["graph", t("view.graph"), "graph"], ["list", t("view.list"), "list"], ["gantt", t("view.gantt"), "gantt"]];
  if (roadmap) {
    return h("div", { class: "page map-page is-compact" },
      h("div", { class: "toolbar map-toolbar map-toolbar-compact", "data-ui-target": "view.map" },
        h("h1", { class: "page-title map-compact-title" }, t("map.title")),
        helpEl,
        viewToggle(S.view, views, (v) => {
          if (v === "gantt") ctx.setView("gantt"); else ctx.setView(v);
        }),
        scopeEl,
        S.view === "roadmap" ? null : h("span", { class: "count", "data-map-count": "1" }, countText || `${S.total ?? S.units.length} ${t("overview.stats.total")}`),
        // "Show linked context" lives in Filters › Graph; the toolbar only says it is on.
        S.filters.context ? h("span", { class: "pill", title: t("map.context") }, t("map.context_on")) : null,
        h("div", { class: "spacer" }),
        S.view === "roadmap" ? null : h("span", { class: "muted map-trace-hint", style: { fontSize: "var(--fs-2xs)" } }, t("map.trace_hint")),
        extraRight,
        h("button", {
          class: "btn sm map-assistant-btn",
          type: "button",
          title: t("assistant.title"),
          "aria-label": t("assistant.title"),
          onclick: () => ctx.openAssistant(),
        }, icon("check", "sm"), h("span", { class: "map-btn-label" }, t("assistant.title")))),
      content);
  }
  return h("div", { class: "page" },
    h("div", { class: "page-head", "data-ui-target": "view.map" },
      h("div", null,
        h("div", { class: "map-title-row" },
          h("h1", { class: "page-title" }, t("map.title")),
          helpEl),
        h("p", { class: "page-sub" }, t("map.subtitle"))),
      h("div", { class: "head-actions" },
        h("button", { class: "ghost-btn", onclick: () => ctx.openAssistant() }, icon("check", "sm"), t("assistant.title")))),
    h("div", { class: "toolbar map-toolbar" },
      viewToggle(S.view, views, (v) => {
        if (v === "gantt") ctx.setView("gantt"); else ctx.setView(v);
      }),
      scopeEl,
      S.view === "roadmap" ? null : h("span", { class: "count", "data-map-count": "1" }, countText || `${S.total ?? S.units.length} ${t("overview.stats.total")}`),
      h("div", { class: "spacer" }),
      // "Show linked context" lives in Filters › Graph; the toolbar only says it is on.
      S.filters.context ? h("span", { class: "pill", title: t("map.context") }, t("map.context_on")) : null,
      S.view === "roadmap" ? null : h("span", { class: "muted", style: { fontSize: "var(--fs-2xs)" } }, t("map.trace_hint")),
      extraRight),
    content);
}
