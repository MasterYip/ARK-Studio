// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { api } from "../api.js";
import { h, clear, emptyState } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { GanttView } from "../gantt.js";
import { attachGraphHeight } from "../components.js";
import { filtersActive } from "../state.js";
import { roadmapPanel } from "../graph-roadmap.js";
import { parseMapQuery } from "../schedules-model.js";
import { createRoadmapProposalReview } from "../roadmap-proposal.js";
import { createRoadmapRunController } from "../roadmap-run-ui.js";
import { buildMapViewsHelpCapsule } from "../concept-help.js";
import { isDemoPreviewActive } from "../demo-preview-guard.js";
import { isSimpleMode } from "../ui-mode.js";
import { topicsExplorer } from "../topic-explorer.js";
import {
  collectScopeLines, collectScopeTopics,
  denseGraphBanner, emptyRoadmapCard, filterGraphByScope, mapScopePill,
  mapScopeToTopicRef, parseMapScope, scopeDisplayLabel,
} from "../map-scope-ui.js";
import { openRoadmapGenerateDispatch } from "../roadmap-dispatch-ui.js";
import { mapPage } from "./map-page.js";
import { graphPanel } from "./plan.js";

let scopeProject = "";
let metaCache = { projectId: "", branches: [], topics: [], loaded: false };
let metaPromise = null;
const topicMembers = new Map();

function ensureScopeMeta(projectId, onLoaded) {
  if (!projectId) return;
  if (metaCache.projectId === projectId && metaCache.loaded) return;
  if (metaCache.projectId !== projectId) {
    metaCache = { projectId, branches: [], topics: [], loaded: false };
    metaPromise = null;
  }
  if (metaPromise) return;
  metaPromise = Promise.all([
    api.branches().catch(() => ({ items: [] })),
    api.topics().catch(() => ({ items: [] })),
  ]).then(([branchData, topicData]) => {
    if (metaCache.projectId !== projectId) return;
    metaCache = {
      projectId,
      branches: Array.isArray(branchData?.items) ? branchData.items : [],
      topics: Array.isArray(topicData?.items) ? topicData.items : [],
      loaded: true,
    };
    metaPromise = null;
    if (metaCache.branches.length || metaCache.topics.length) onLoaded?.();
  }).catch(() => { metaPromise = null; });
}

function syncSimpleTopicsScope(ctx, scope, prefix) {
  if (!isSimpleMode(ctx?.S?.session?.user)) return;
  topicsExplorer(ctx)?.setActive?.(mapScopeToTopicRef(scope, prefix));
}

export function renderMap(host, ctx) {
  const S = ctx.S;
  const projectId = S.project?.id || "";
  if (scopeProject !== projectId) {
    scopeProject = projectId;
    if (S.mapScopeProject !== projectId) S.mapScope = "";
    S.mapScopeProject = projectId;
    topicMembers.clear();
    runCtrl?.destroy();
    runCtrl = null;
  }
  clear(host);
  const mapQuery = parseMapQuery(location.hash);
  if (mapQuery.roadmap || mapQuery.proposal) S.view = "roadmap";
  // Links and remembered views from before T-0754 may still say "list".
  if (!["graph", "gantt"].includes(S.view)) S.view = "roadmap";

  const isDemo = Boolean(S.project?.demo || projectId === "ark-demo" || isDemoPreviewActive(ctx));
  const readOnly = Boolean(ctx.readOnly);
  if (S.view === "roadmap" && !isDemo && !readOnly) {
    if (!runCtrl || runCtrl.getState().disposed || runCtrl.projectId !== projectId || runCtrl.ctx !== ctx) {
      runCtrl?.destroy();
      runCtrl = createRoadmapRunController(ctx, {
        projectId,
        isDemo,
        readOnly,
        host,
        isRoadmapView: () => (!S.tab || S.tab === "map") && S.view === "roadmap",
        onCompleted: () => {
          shown?.proposal?.reload?.();
          shown?.roadmap?.load?.();
          if (typeof window !== "undefined") window.dispatchEvent(new Event("ark:revision"));
          if (typeof document !== "undefined") document.dispatchEvent(new CustomEvent("ark:needs-changed", { detail: { ctx } }));
        },
        onStateChange: () => {
          shown?.proposal?.refreshRunAction?.();
        },
      });
    } else {
      runCtrl.setHost(host);
      runCtrl.refresh?.({ silent: true });
    }
  } else if (runCtrl) {
    runCtrl.destroy();
    runCtrl = null;
  }

  const prefix = S.project?.settings?.branches?.prefix || "branch";
  const branches = metaCache.projectId === projectId ? metaCache.branches : [];
  const topicsRaw = metaCache.projectId === projectId ? metaCache.topics : [];
  const lines = collectScopeLines(branches, S.units || [], prefix);
  const topics = collectScopeTopics(topicsRaw);
  const scope = String(S.mapScope || "").trim();
  syncSimpleTopicsScope(ctx, scope, prefix);

  const scopeEl = mapScopePill(ctx, {
    scope,
    lines,
    topics,
    onSelect: (nextScope) => {
      S.mapScope = nextScope || "";
      S.mapScopeProject = projectId;
      syncSimpleTopicsScope(ctx, S.mapScope, prefix);
      renderMap(host, ctx);
    },
  });
  const helpEl = buildMapViewsHelpCapsule();

  const body = S.view === "graph"
    ? graphBody(ctx, S, { projectId, prefix, scope, scopeEl, host })
    : S.view === "gantt"
      ? ganttBody(ctx, S, { projectId, prefix, scope })
      : roadmapBody(ctx, S, { projectId, prefix, scope, lines, topics, isDemo, readOnly, runCtrl });

  let countText = "";
  if (S.view === "graph" && scope) {
    const parsed = parseMapScope(scope, prefix);
    const key = parsed.kind === "topic" ? `${projectId}:${parsed.uid}` : "";
    const scoped = filterGraphByScope(S.graph?.nodes || [], S.graph?.edges || [], scope, {
      prefix, topicMemberIds: key ? topicMembers.get(key) || null : null,
    });
    countText = `${scoped.nodes.length} ${t("overview.stats.total")}`;
  }
  const page = mapPage(ctx, body, {
    roadmap: true,
    scopeEl,
    helpEl,
    countText,
    extraRight: S.view === "roadmap" ? runCtrl?.el || null : null,
  });
  host.appendChild(page);
  runCtrl?.setHost(page);

  ensureScopeMeta(projectId, () => {
    if (host.isConnected && S.tab === "map" && (S.project?.id || "") === projectId) {
      renderMap(host, ctx);
    }
  });
}

function graphBody(ctx, S, { projectId, prefix, scope, scopeEl, host }) {
  const wrap = h("div", null);
  const banner = denseGraphBanner({
    nodeCount: (S.graph?.nodes || []).length,
    scope,
    hasFilters: filtersActive(S.filters),
    onSwitchRoadmap: () => ctx.setView("roadmap"),
    onOpenScope: () => scopeEl?._openScopeMenu?.(),
  });
  if (banner) wrap.appendChild(banner);
  if (S.graph?.context_count) {
    wrap.appendChild(h("div", { class: "banner" }, icon("info", "sm"),
      h("div", null, t("graph.context_banner", { n: S.graph.context_count }))));
  }
  const parsed = parseMapScope(scope, prefix);
  const memberKey = parsed.kind === "topic" ? `${projectId}:${parsed.uid}` : "";
  const scopeFilter = scope ? (nodes, edges) => {
    const next = filterGraphByScope(nodes, edges, scope, {
      prefix,
      topicMemberIds: memberKey ? topicMembers.get(memberKey) || null : null,
    });
    const countNode = host.querySelector?.('[data-map-count="1"]');
    if (countNode) countNode.textContent = `${next.nodes.length} ${t("overview.stats.total")}`;
    return next;
  } : null;

  let activeGraph = null;
  wrap.appendChild(graphPanel(ctx, S, { scopeFilter, onGraph: (g) => { activeGraph = g; } }));

  if (memberKey && !topicMembers.has(memberKey)) {
    api.topic(parsed.uid).then((data) => {
      const ids = new Set([parsed.uid]);
      if (data?.topic?.id != null) ids.add(data.topic.id);
      if (data?.topic?.uid) ids.add(data.topic.uid);
      for (const m of data?.members || []) {
        if (m?.id != null) ids.add(m.id);
        if (m?.uid) ids.add(m.uid);
      }
      topicMembers.set(memberKey, ids);
      if (activeGraph && host.isConnected && S.tab === "map" && S.view === "graph" && S.mapScope === scope) {
        activeGraph.setData(S.graph?.nodes || [], S.graph?.edges || [], { selected: null, layout: activeGraph.layout });
      }
    }).catch(() => { /* keep partial topic match if offline */ });
  }
  return attachGraphHeight(wrap, ctx, ".graph-panel");
}

function ganttBody(ctx, S, { projectId, prefix, scope }) {
  const rawItems = S.timeline?.items || S.units || [];
  const parsed = parseMapScope(scope, prefix);
  const memberKey = parsed.kind === "topic" ? `${projectId}:${parsed.uid}` : "";
  const items = scope
    ? filterGraphByScope(rawItems, [], scope, { prefix, topicMemberIds: memberKey ? topicMembers.get(memberKey) || null : null }).nodes
    : rawItems;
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
let runCtrl = null;

function roadmapBody(ctx, S, { projectId, prefix, scope, lines, topics, isDemo, readOnly, runCtrl: activeRun }) {
  const scopeLabel = scopeDisplayLabel(scope, { lines, topics, prefix });
  const metaSig = `${lines.length}:${topics.length}:${isDemo ? 1 : 0}`;
  const showingEmpty = Boolean(shown?.roadmap?.el?.querySelector?.(".graph-roadmap-empty"));
  const needsRebuild = !shown || shown.project !== projectId || shown.ctx !== ctx
    || shown.scope !== scope || shown.runCtrl !== activeRun || (showingEmpty && shown.metaSig !== metaSig);
  if (needsRebuild) {
    if (shown?.emptyRunEl) shown.runCtrl?.removeTrigger?.(shown.emptyRunEl);
    shown?.roadmap.destroy();
    shown?.proposal?.destroy();
    const emptyRunEl = activeRun
      ? activeRun.createTrigger({ className: "btn sm primary roadmap-run-btn", dataAttr: "data-empty-roadmap-run" })
      : null;
    shown = {
      project: projectId,
      ctx,
      scope,
      metaSig,
      runCtrl: activeRun,
      emptyRunEl,
      roadmap: roadmapPanel({
        roadmapScope: scope,
        onSelect: (unit, dbl, event) => ctx.openUnit(unit.uid, event ? { x: event.clientX, y: event.clientY } : null),
        onOpenSettings: isDemo || readOnly ? null : () => ctx.openSettingsAt?.("schedules"),
        onError: (err) => ctx.toast?.(err.message || String(err), "err"),
        renderEmpty: () => emptyRoadmapCard({
          scope,
          scopeLabel,
          isDemo,
          readOnly,
          lines,
          topics,
          runScheduleEl: emptyRunEl,
          onGenerate: isDemo || readOnly ? null : () => {
            openRoadmapGenerateDispatch(ctx, {
              projectName: S.project?.name || "",
              scope,
              scopeLabel,
              prefix,
            });
          },
          onSelectScope: (nextScope) => {
            S.mapScope = nextScope || "";
            S.mapScopeProject = projectId;
            syncSimpleTopicsScope(ctx, S.mapScope, prefix);
            ctx.setView("graph");
          },
          onSwitchGraph: () => ctx.setView("graph"),
          onOpenSettings: isDemo || readOnly ? null : () => ctx.openSettingsAt?.("schedules"),
        }),
      }),
    };
    shown.proposal = scope ? null : createRoadmapProposalReview(ctx, shown.roadmap, {
      onRunRoadmapSchedule: activeRun ? (preview, anchorEl) => activeRun.triggerForProposal(preview, anchorEl) : null,
      getRunScheduleState: activeRun ? (preview) => activeRun.stateForProposal(preview) : null,
    });
  }
  const query = parseMapQuery(location.hash);
  const preferred = query.proposal || S.mapProposal || "";
  if (!query.proposal && S.mapProposal) S.mapProposal = "";
  const wrap = h("div", null, shown.proposal ? shown.proposal.panel : null, shown.roadmap.panel);
  shown.roadmap.show(true);
  shown.proposal?.sync({ preferredRun: preferred });
  return attachGraphHeight(wrap, ctx, ".graph-panel");
}
