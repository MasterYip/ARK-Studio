// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Scheduled roadmap suggestion acceptance (T-0818): Home/Needs cards stay one
// notification and jump here; Map > Roadmap shows the current/proposed preview
// toggle, stale warning, and accept (POST accept_roadmap) / send-back link.
import { api } from "./api.js";
import { clear, h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import {
  isRoadmapProposalItem, pendingRoadmapRuns, roadmapAcceptBody, roadmapHighlightForView, roadmapMapHash,
  roadmapPreviewPending, roadmapProposalCopyKeys, roadmapProposalDocument, roadmapProposalMeta,
  roadmapProposalRunId, roadmapProposalSourceKind, roadmapProposalState, roadmapProposalSummary,
  parseMapQuery, selectRoadmapProposal,
} from "./schedules-model.js";

export { isRoadmapProposalItem };

function report(ctx, message, kind = "ok") {
  if (ctx?.toast) ctx.toast(message, kind);
  else if (kind === "err") console.error(message);
}

/** Navigate to Map > Roadmap with a proposal selected. */
export function navigateToRoadmapProposal(ctx, run = "") {
  const id = String(run || "").trim();
  if (!ctx) return;
  if (ctx.S) {
    ctx.S.view = "roadmap";
    if (id) ctx.S.mapProposal = id;
  }
  const hash = roadmapMapHash(id);
  if (typeof ctx.navigate === "function") ctx.navigate("map", null, null, { hash });
  else ctx.navigateWorkspace?.("map");
}

/** Home/Needs roadmap card click: go to Map > Roadmap (not the unit drawer). */
export function openRoadmapProposalCard(ctx, item, targetCtx = null) {
  if (!roadmapProposalMeta(item)) return false;
  const run = roadmapProposalRunId(item);
  const target = targetCtx || ctx;
  const projectId = String(item?.projectId || item?.rawItem?.project_id || "").trim();
  const current = String(ctx?.S?.project?.id || "").trim();
  if (projectId && current && projectId !== current) {
    if (typeof target?.openProject === "function") {
      target.openProject(projectId, roadmapMapHash(run));
      return true;
    }
    if (typeof ctx?.switchProject === "function") {
      ctx.switchProject({ id: projectId, name: item.projectName || projectId },
        { afterOpen: () => navigateToRoadmapProposal(ctx, run) }).catch(() => {});
      return true;
    }
  }
  navigateToRoadmapProposal(target, run);
  return true;
}

/** The single notification action for a roadmap proposal card on Home. */
export function roadmapProposalCardActions({ mkBtn, open, label = "" }) {
  return [mkBtn(label || t("schedule.roadmap_review_open"), open, {
    primary: true, iconName: "route", action: "open-roadmap-proposal",
  })];
}

/** The review panel + roadmap preview controller mounted by Map > Roadmap. */
export function createRoadmapProposalReview(ctx, roadmapPanel, { onRunRoadmapSchedule = null, getRunScheduleState = null } = {}) {
  const host = h("div", { class: "roadmap-proposal-host", "data-roadmap-proposal-host": "1" });
  let previews = [];
  let selectedRun = "";
  let preferredRun = "";
  let autoProposed = "";
  let view = "current"; // "current" | "proposed"
  let loaded = false;
  let busy = false;
  let error = "";
  let loadSeq = 0;
  let refreshTimer = 0;
  let disposed = false;
  let lastRenderSig = "";
  let hasRendered = false;

  const current = () => previews.find((p) => p.run === selectedRun) || previews[0] || null;
  const resolveRunAction = (p, st, sourceKind) => {
    if (!p || !st?.stale || sourceKind !== "schedule" || typeof onRunRoadmapSchedule !== "function") return null;
    if (typeof getRunScheduleState === "function") {
      const state = getRunScheduleState(p);
      if (!state || !state.visible) return null;
      return { running: Boolean(state.running), disabled: Boolean(state.disabled), title: String(state.title || "") };
    }
    return { running: false, disabled: false, title: "" };
  };
  const renderSignature = () => {
    const active = current();
    const activeSource = active ? roadmapProposalSourceKind(active) : "";
    const activeState = active ? roadmapProposalState(active) : null;
    const runAction = resolveRunAction(active, activeState, activeSource);
    return JSON.stringify({
      selectedRun,
      view,
      busy,
      error,
      ...(typeof onRunRoadmapSchedule === "function" ? { runAction } : {}),
      previews: previews.map((pv) => ({
        run: pv.run || "",
        task: pv.task || "",
        task_name: pv.task_name || "",
        scope: pv.scope || "",
        base_revision: pv.base_revision ?? null,
        current_revision: pv.current_revision ?? null,
        stale: Boolean(pv.stale),
        applied_at: pv.applied_at || "",
        applied_revision: pv.applied_revision || 0,
        review_unit: pv.review_unit || "",
        review_status: pv.review_status || "",
        state: roadmapProposalState(pv),
        summary: roadmapProposalSummary(pv),
        current: roadmapProposalDocument(pv, "current"),
        proposed: roadmapProposalDocument(pv, "proposed"),
      })),
    });
  };

  function applyDocument() {
    const p = current();
    if (!p || !roadmapPreviewPending(p)) {
      roadmapPanel.setDocument?.(null);
      return;
    }
    const highlight = roadmapHighlightForView(p, view);
    roadmapPanel.setDocument?.(roadmapProposalDocument(p, view), { highlight });
  }

  function render() {
    const sig = renderSignature();
    if (hasRendered && sig === lastRenderSig) return;
    lastRenderSig = sig;
    hasRendered = true;
    clear(host);
    const p = current();
    if (!p) {
      host.hidden = true;
      applyDocument();
      return;
    }
    host.hidden = false;
    const sourceKind = roadmapProposalSourceKind(p);
    const copy = roadmapProposalCopyKeys(p);
    const st = roadmapProposalState(p);
    const sum = roadmapProposalSummary(p);
    const scopeLabel = p.scope
      ? t("schedule.roadmap_scope_scoped", { scope: p.scope })
      : t("schedule.roadmap_scope_project");
    const meta = [p.task_name || p.task || "", scopeLabel].filter(Boolean).join(" · ");
    const toggle = h("div", { class: "roadmap-proposal-toggle", role: "group", "aria-label": t("schedule.roadmap_toggle_label") },
      h("button", {
        class: `btn sm roadmap-proposal-toggle-btn${view === "current" ? " primary" : " ghost"}`, type: "button",
        "data-roadmap-proposal-view": "current", "aria-pressed": String(view === "current"),
        onclick: () => { if (view !== "current") { view = "current"; applyDocument(); render(); } },
      }, t("schedule.roadmap_toggle_current")),
      h("button", {
        class: `btn sm roadmap-proposal-toggle-btn${view === "proposed" ? " primary" : " ghost"}`, type: "button",
        "data-roadmap-proposal-view": "proposed", "aria-pressed": String(view === "proposed"),
        disabled: st.applied || st.retired || !roadmapProposalDocument(p, "proposed") ? true : undefined,
        onclick: () => { if (view !== "proposed") { view = "proposed"; applyDocument(); render(); } },
      }, t("schedule.roadmap_toggle_proposed")));
    let warning = null;
    if (st.applied) {
      warning = h("div", { class: "roadmap-proposal-warning is-applied", "data-roadmap-proposal-state": "applied", role: "status" },
        icon("info", "sm"), h("span", null, t("schedule.roadmap_applied", { rev: p.applied_revision || p.applied_at || "" })));
    } else if (st.retired) {
      warning = h("div", { class: "roadmap-proposal-warning is-retired", "data-roadmap-proposal-state": "retired", role: "status" },
        icon("info", "sm"), h("div", null,
          h("strong", null, t("schedule.roadmap_retired_title")),
          h("p", null, t(copy.retired))));
    } else if (st.stale) {
      warning = h("div", { class: "roadmap-proposal-warning is-stale", "data-roadmap-proposal-state": "stale", role: "alert" },
        icon("alert", "sm"), h("div", null,
          h("strong", null, t("schedule.roadmap_stale_title")),
          h("p", null, t(copy.staleWarning, { base: p.base_revision, current: p.current_revision })),
          h("p", { class: "muted" }, t(copy.rerunHint))));
    }
    const activeHighlight = roadmapPreviewPending(p) ? roadmapHighlightForView(p, view) : null;
    const highlightChip = activeHighlight
      ? h("span", {
        class: `roadmap-proposal-highlight-chip ${view === "proposed" ? "is-diff-added" : "is-diff-removed"}`,
        "data-roadmap-proposal-highlight": view === "proposed" ? "added" : "removed",
      },
      h("i", { class: "rm-diff-dot", "aria-hidden": "true" }),
      t(view === "proposed" ? "schedule.roadmap_highlight_added" : "schedule.roadmap_highlight_removed"))
      : null;
    const summary = h("div", { class: "roadmap-proposal-summary", "data-roadmap-proposal-summary": "1" },
      h("span", { "data-roadmap-proposal-counts": "1" }, t("schedule.roadmap_summary", {
        currentLanes: sum.currentLanes, currentPoints: sum.currentPoints,
        proposedLanes: sum.proposedLanes, proposedPoints: sum.proposedPoints,
      })),
      sum.changed ? h("span", { class: "muted", "data-roadmap-proposal-diff": "1" }, t("schedule.roadmap_diff_added_removed", {
        addedLanes: sum.addedLanes, addedPoints: sum.addedPoints,
        removedLanes: sum.removedLanes, removedPoints: sum.removedPoints,
      })) : null,
      highlightChip,
      sum.changed && (sum.addedBranches || sum.addedMerges) ? h("span", { class: "muted", "data-roadmap-proposal-branches": "1" }, t("schedule.roadmap_diff_branches_merges", {
        addedBranches: sum.addedBranches, addedMerges: sum.addedMerges,
      })) : null,
      sum.goalChanged ? h("span", { class: "muted", "data-roadmap-proposal-goal": "1" }, t("schedule.roadmap_goal_changed")) : null);
    const canAccept = !st.applied && !st.retired && !st.stale;
    const acceptBtn = h("button", {
      class: "btn sm primary", type: "button", "data-accept-roadmap": p.run,
      disabled: busy || !canAccept ? true : undefined,
      title: st.stale ? t("schedule.roadmap_accept_stale_hint", { base: p.base_revision, current: p.current_revision }) : undefined,
      onclick: () => accept(p),
    }, icon("check", "sm"), t(busy ? "schedule.roadmap_accepting" : "schedule.roadmap_accept"));
    const reviewBtn = p.review_unit ? h("button", {
      class: "btn sm ghost", type: "button", "data-roadmap-review-unit": p.review_unit,
      title: t("schedule.roadmap_review_unit_hint"),
      onclick: () => ctx?.openUnit?.(p.review_unit),
    }, icon("message", "sm"), t("schedule.roadmap_review_unit")) : null;
    const runAction = resolveRunAction(p, st, sourceKind);
    let rerunBtn = null;
    if (runAction) {
      rerunBtn = h("button", {
        class: `btn sm primary roadmap-run-btn${runAction.running ? " is-running" : ""}`,
        type: "button",
        "data-roadmap-rerun-schedule": p.run,
        disabled: runAction.disabled ? true : undefined,
        title: runAction.title || undefined,
        "aria-busy": runAction.running ? "true" : "false",
        onclick: (event) => onRunRoadmapSchedule(p, event?.currentTarget || rerunBtn),
      }, icon("refresh", "sm"), t(runAction.running ? "schedule.roadmap_updating_btn" : "schedule.roadmap_rerun_now"));
    }
    const schedulesBtn = sourceKind === "schedule" && typeof ctx?.openSettingsAt === "function" ? h("button", {
      class: "btn sm ghost", type: "button", "data-roadmap-open-schedules": "1",
      onclick: () => ctx.openSettingsAt("schedules"),
    }, icon("clock", "sm"), t("schedule.roadmap_open_schedules")) : null;
    const others = previews.filter((item) => item.run !== p.run);
    const switchList = others.length ? h("div", { class: "roadmap-proposal-others" },
      h("span", { class: "muted" }, t("schedule.roadmap_more", { n: others.length })),
      others.map((item) => h("button", {
        class: "btn sm ghost", type: "button", "data-roadmap-proposal-switch": item.run,
        onclick: () => {
          selectedRun = item.run;
          view = "current";
          applyDocument();
          render();
        },
      }, `${item.scope ? t("schedule.roadmap_scope_scoped", { scope: item.scope }) : t("schedule.roadmap_scope_project")} · ${item.task_name || item.run}`))) : null;
    host.append(h("section", {
      class: `roadmap-proposal${st.stale ? " is-stale" : ""}`, "data-roadmap-proposal-panel": p.run,
      "data-roadmap-source-kind": sourceKind,
      "aria-label": t("schedule.roadmap_review_title"),
    },
    h("div", { class: "roadmap-proposal-head" },
      h("div", null,
        h("h2", { class: "roadmap-proposal-title" }, t("schedule.roadmap_review_title")),
        h("p", { class: "roadmap-proposal-meta" }, meta),
        h("p", { class: "roadmap-proposal-meta" }, t(copy.subtitle))),
      toggle),
    warning,
    summary,
    error ? h("div", { class: "roadmap-proposal-error", role: "alert" }, t("schedule.roadmap_load_failed"), " ", error) : null,
    h("div", { class: "roadmap-proposal-actions" }, acceptBtn, rerunBtn, reviewBtn, schedulesBtn,
      h("span", { class: "spacer" }), switchList)));
    applyDocument();
  }

  async function accept(preview) {
    if (busy || !preview) return;
    busy = true;
    render();
    try {
      const res = await api.schedulesPost(roadmapAcceptBody(preview.run, preview.review_unit));
      const rev = res?.applied?.revision ?? "";
      busy = false;
      view = "current";
      if (ctx?.S) ctx.S.mapProposal = "";
      if (typeof location !== "undefined" && String(location.hash || "").includes("proposal=")) {
        try { history.replaceState(history.state, "", "#/map?roadmap=1"); } catch { /* ignore */ }
      }
      report(ctx, t("schedule.roadmap_accept_ok", { rev }), "ok");
      preferredRun = "";
      autoProposed = "";
      await load();
      if (typeof window !== "undefined") window.dispatchEvent(new Event("ark:revision"));
      if (ctx?.S && Array.isArray(ctx.S.needsYou)) {
        ctx.S.needsYou = ctx.S.needsYou.filter((it) => it?.uid !== preview.review_unit);
        if (typeof document !== "undefined") document.dispatchEvent(new CustomEvent("ark:needs-changed", { detail: { ctx } }));
      }
    } catch (err) {
      busy = false;
      report(ctx, err?.message || String(err), "err");
      await load(); // show/refresh the stale warning and keep the proposal in review
    }
  }

  async function load() {
    const seq = ++loadSeq;
    error = "";
    let schedules;
    try {
      schedules = await api.schedules();
    } catch (err) {
      if (seq !== loadSeq || disposed) return;
      error = err?.message || String(err);
      render();
      return;
    }
    if (seq !== loadSeq || disposed) return;
    const runs = pendingRoadmapRuns(schedules);
    const preferred = String(preferredRun || "").trim();
    const candidates = [];
    if (preferred) {
      const found = (schedules.runs || []).find((run) => run.id === preferred);
      if (found) candidates.push(found);
    }
    for (const run of runs) {
      if (!candidates.some((item) => item.id === run.id)) candidates.push(run);
    }
    const next = [];
    if (preferred && !candidates.some((item) => item.id === preferred)) {
      try {
        const pv = await api.scheduleRoadmapPreview(preferred);
        if (seq !== loadSeq || disposed) return;
        if (pv) next.push(pv);
      } catch (err) {
        if (seq !== loadSeq || disposed) return;
        error = err?.message || String(err);
      }
    }
    for (const run of candidates.slice(0, 6)) {
      try {
        const pv = await api.scheduleRoadmapPreview(run.id);
        if (seq !== loadSeq || disposed) return;
        if (pv) next.push(pv);
      } catch (err) {
        if (seq !== loadSeq || disposed) return;
        if (run.id === preferred) error = err?.message || String(err);
      }
    }
    if (seq !== loadSeq || disposed) return;
    previews = next.filter((pv) => roadmapPreviewPending(pv) || (preferred && pv.run === preferred));
    const pending = previews.filter(roadmapPreviewPending);
    const preferredHit = preferred ? previews.find((pv) => pv.run === preferred) : null;
    const chosen = preferredHit || selectRoadmapProposal(pending, preferred);
    if (chosen) {
      const changedRun = selectedRun !== chosen.run;
      selectedRun = chosen.run;
      if (preferred && chosen.run === preferred && roadmapPreviewPending(chosen) && autoProposed !== preferred) {
        view = "proposed";
        autoProposed = preferred;
      } else if (changedRun || !roadmapPreviewPending(chosen)) {
        view = "current";
      }
    } else {
      selectedRun = "";
      view = "current";
    }
    loaded = true;
    render();
  }

  function sync({ preferredRun: nextPreferred = "" } = {}) {
    const pref = String(nextPreferred || "").trim();
    const changed = pref !== preferredRun;
    if (changed) preferredRun = pref;
    if (!loaded || (changed && pref)) {
      load();
      return;
    }
    if (pref && selectedRun !== pref) {
      selectedRun = pref;
      autoProposed = "";
      load();
      return;
    }
    applyDocument();
  }

  const onRevision = () => {
    if (disposed || !host.isConnected) return;
    clearTimeout(refreshTimer);
    refreshTimer = setTimeout(() => { if (!disposed && host.isConnected) load(); }, 900);
  };
  const onHash = () => {
    if (disposed || !host.isConnected) return;
    const q = parseMapQuery(typeof location !== "undefined" ? location.hash : "");
    if (q.proposal && q.proposal !== preferredRun) {
      preferredRun = q.proposal;
      autoProposed = "";
      load();
    }
  };
  if (typeof window !== "undefined") {
    window.addEventListener("ark:revision", onRevision);
    window.addEventListener("hashchange", onHash);
  }

  return {
    panel: host,
    sync,
    reload: load,
    refreshRunAction() {
      if (!disposed && loaded) render();
    },
    destroy() {
      disposed = true;
      hasRendered = false;
      lastRenderSig = "";
      clearTimeout(refreshTimer);
      if (typeof window !== "undefined") {
        window.removeEventListener("ark:revision", onRevision);
        window.removeEventListener("hashchange", onHash);
      }
      clear(host);
      host.remove();
    },
  };
}
