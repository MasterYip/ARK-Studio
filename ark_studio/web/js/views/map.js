// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, clear, emptyState } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { GanttView } from "../gantt.js";
import { attachGraphHeight } from "../components.js";
import { roadmapPanel } from "../graph-roadmap.js";
import { parseMapQuery } from "../schedules-model.js";
import { createRoadmapProposalReview } from "../roadmap-proposal.js";
import { mapPage } from "./map-page.js";
import { graphPanel } from "./plan.js";

export function renderMap(host, ctx) {
  const S = ctx.S;
  clear(host);
  const mapQuery = parseMapQuery(location.hash);
  if (mapQuery.roadmap || mapQuery.proposal) S.view = "roadmap";
  // Links and remembered views from before T-0754 may still say "list".
  if (!["graph", "gantt"].includes(S.view)) S.view = "roadmap";
  const page = mapPage(ctx,
    S.view === "graph" ? graphBody(ctx, S) :
      S.view === "gantt" ? ganttBody(ctx, S) : roadmapBody(ctx, S), { roadmap: true });
  host.appendChild(page);
}

function graphBody(ctx, S) {
  const wrap = h("div", null);
  if (S.graph?.context_count) {
    wrap.appendChild(h("div", { class: "banner" }, icon("info", "sm"),
      h("div", null, t("graph.context_banner", { n: S.graph.context_count }))));
  }
  wrap.appendChild(graphPanel(ctx, S));
  return attachGraphHeight(wrap, ctx, ".graph-panel");
}

function ganttBody(ctx, S) {
  const items = S.timeline?.items || S.units || [];
  if (!items.some((u) => u.start_at || u.end_at)) {
    return emptyState(t("gantt.no_dates"));
  }
  const host = h("div");
  const gantt = new GanttView(host, {
    items,
    groupBy: S.ganttGroup || "type",
    zoom: S.ganttZoom || 1,
    onSelect: (unit, dbl, event) => ctx.openUnit(unit.uid, event ? { x: event.clientX, y: event.clientY } : null),
  });
  ctx.trackGantt(gantt);
  return host;
}

// Live changes re-render the page: keep the project's roadmap element, so its
// scroll position, zoom and open step stay.
let shown = null;

function roadmapBody(ctx, S) {
  const project = S.project?.id || "";
  if (shown?.project !== project || shown.ctx !== ctx) {
    shown?.roadmap.destroy();
    shown?.proposal?.destroy();
    shown = { project, ctx, roadmap: roadmapPanel({
      onSelect: (unit, dbl, event) => ctx.openUnit(unit.uid, event ? { x: event.clientX, y: event.clientY } : null),
      onOpenSettings: () => ctx.openSettingsAt?.("schedules"),
      onError: (err) => ctx.toast?.(err.message || String(err), "err"),
    }) };
    shown.proposal = createRoadmapProposalReview(ctx, shown.roadmap);
  }
  const query = parseMapQuery(location.hash);
  const preferred = query.proposal || S.mapProposal || "";
  shown.proposal.sync({ preferredRun: preferred });
  if (!query.proposal && S.mapProposal) S.mapProposal = "";
  const wrap = h("div", null, shown.proposal.panel, shown.roadmap.panel);
  shown.roadmap.show(true);
  return attachGraphHeight(wrap, ctx, ".graph-panel");
}
