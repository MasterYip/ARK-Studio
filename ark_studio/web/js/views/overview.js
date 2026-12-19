// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, clear, fmtDate, fmtDateTime, relativeTime, percent } from "../dom.js";
import { appendFolded } from "../show-more.js";
import { t, getLang, logLabel, statusLabel, typeLabel } from "../i18n.js";
import { icon } from "../icons.js";
import { actorEl, openModal, toast } from "../components.js";
import { api } from "../api.js";
import {
  bulkAcceptable, filterNeeds, groupNeeds, needsFacets, needsFilterActive, needsKind, normalizeNeedsFilter, sortMineFirst,
  groupNeedsTree, itemBranches, cardKeys, cardUnseen,
} from "../needs-model.js";
import {
  NEEDS_CHANGED, REVIEW_SEEN, bulkAcceptDialog, closeNeedsFilters, needsEntryCard, needsFilterBar, needsFilterFor, needsProjectKey, saveNeedsFilter,
  watchNeedsSeen, assignedSection, repliesSection, branchesData, refreshBranches,
  refreshScheduleFailing, scheduleFailingRows, storedNeedsLayout, needsLayoutToggle, lineTreeSections,
  countBubbleEl, needsNewKeys, refreshNeedsNew,
  lineFoldBar, registerLineTree,
} from "../needs-ui.js";
import { reviewKindOf } from "../review-model.js";
import { centerEntries } from "../home-center-model.js";
import { cachedBoard } from "../board-ui.js";
import { sessionNotices } from "../session-notices.js";
import { currentUsername, displayName, userAvatar } from "../users.js";
import { agentQuestionsSection } from "../agent-questions-ui.js";
import { homeIsBoard } from "../home-flags.js";
import { homeCenterPanel, resetPanelOrder } from "../home-center.js";
import { startPanel, setupNeedsRow, loadSetupState } from "./onboarding.js";
import { openSetupReview } from "./setup-resources.js";
import { needsConfirm } from "../setup-review-model.js";
import { preserveLineFoldScroll } from "../line-fold-scroll.js";
import { homeSupportCard, homeDeadlines } from "../support-panel.js";
import {
  agentConnection, checklistCard, checklistItems, checklistRestorable, dismissChecklist, restoreChecklist, tutorialChapters, tutorialTopic,
} from "../home-model.js";
import { GraphView } from "../graph.js";
import { fillProgressively } from "../progressive-list.js";
import { backdropSample } from "../graph-core.js";
import { heroBudget, heroGraphSample } from "../home-filter-model.js";
import { homeFilterLine } from "../home-filter-ui.js";
import { desktopUpdateBanner } from "../desktop-update.js";
import { OPEN_AGENT_CONVERSATION } from "../agent-messages.js";
import { getCurveWindow, runtimeCommandPanel } from "../home-widgets.js";
import { normalizeCurveWindow } from "../home-widgets-model.js";
import { applyTokenSeriesToPulse, fetchTokenSeriesWindow } from "../token-series-store.js";
import { homeFilterQuery } from "../profile.js";
import { isSimpleMode } from "../ui-mode.js";
import { currentOnboardingFlow, renderOnboardingWalkthrough, setOnboardingLockAttr, setDemoPreviewAttr } from "./onboarding-walkthrough.js";
import { saveOnboardingRecord, isProjectSetupConfirmed } from "../onboarding-flow-model.js";
import { guidanceKey, readGuidance } from "../guidance-model.js";
import { demoPreviewBanner } from "../demo-preview-guard.js";
import { renderSimpleHome, hasMountedReadingOrWaterfallFeed } from "./simple-home.js";
import { pluginMainSlots, cleanupPluginSlots } from "../plugin-host.js";

function withHomeSlot(target, nodes, ctx) {
  const items = pluginMainSlots(target, ctx);
  if (!items.length) return nodes;
  const before = items.filter((s) => s.mode === "before").map((s) => s.el);
  const replace = items.filter((s) => s.mode === "replace").map((s) => s.el);
  const after = items.filter((s) => s.mode === "after").map((s) => s.el);
  return replace.length ? [...before, ...replace, ...after] : [...before, ...nodes, ...after];
}

// Home is a dashboard over GET /api/project/overview (see
// docs/guide/home-overview.md): one card per question, numbers first, and every
// count links to the filtered view it summarises.

const OPEN = ["inbox", "open", "active", "review", "blocked"];
const STAGE_ICONS = { capture: "bulb", plan: "route", evidence: "target", execute: "tasks", make: "palette", share: "send" };

export function renderOverview(host, ctx) {
  const S = ctx.S;
  resetPanelOrder(needsProjectKey(ctx));
  const simple = isSimpleMode(S.session?.user);
  const flow = simple ? currentOnboardingFlow(ctx) : null;
  const launchPendingTour = () => { try { saveOnboardingRecord(localStorage, S.session?.user || "local", { tourPending: false }); } catch { /* ignore */ } setTimeout(() => { ctx.guidance?.start?.({ restart: true }); }, 160); };
  const onUnlock = ({ startTour = true } = {}) => {
    setOnboardingLockAttr(false); if (startTour) launchPendingTour(); ctx.renderTopbar?.(); renderOverview(host, ctx);
  };
  if (flow?.locked && host.firstElementChild?.__refreshWalkthrough?.({ onUnlock, relocalize: true })) { setOnboardingLockAttr(true); setDemoPreviewAttr(false); return; }
  cleanupPluginSlots(host); clear(host);
  const ov = S.overview || null;
  if (simple) {
    if (flow.locked) { setOnboardingLockAttr(true); setDemoPreviewAttr(false); host.appendChild(renderOnboardingWalkthrough(ctx, { onUnlock })); return; }
    setOnboardingLockAttr(false); setDemoPreviewAttr(Boolean(flow.demoPreview));
    const project = S.project || {};
    let syncStarterBtn = null;
    const starter = startPanel(ctx, { externalToggle: true, simpleMode: true, onToggle: (collapsed) => syncStarterBtn?.(collapsed) });
    const pulseKey = `ark.simplePulseOpen.v1:${project.id || "local"}`;
    let pulseOpen = false; try { pulseOpen = localStorage.getItem(pulseKey) === "1"; } catch { /* ignore */ }
    const pulseEl = pulsePanel(ctx, ov); pulseEl.hidden = !pulseOpen;
    let topRow = null;
    const heroEl = heroCard(ctx, ov, { starterPanel: starter, simpleMode: true, pulseOpen, onBindStarterSync: (fn) => { syncStarterBtn = fn; }, onTogglePulse: (next) => { pulseOpen = Boolean(next); const livePulse = topRow?.querySelector(":scope > .ov-cmd.is-summary") || pulseEl; livePulse.hidden = !pulseOpen; topRow?.classList.toggle("is-single", !pulseOpen); try { localStorage.setItem(pulseKey, pulseOpen ? "1" : "0"); } catch { /* ignore */ } } });
    topRow = h("div", { class: `ov-top${pulseOpen ? "" : " is-single"}` }, heroEl, pulseEl);
    const banners = [flow.demoPreview ? demoPreviewBanner(ctx) : null, desktopUpdateBanner(), project.id === TUTORIAL_ID ? tutorialBanner(ctx) : null, ...withHomeSlot("home.top", [], ctx), ...withHomeSlot("home.hero", [topRow], ctx), starter, checklistPanel(ctx, ov)].filter(Boolean);
    host.appendChild(renderSimpleHome(ctx, ov, { banners, renderLinesView: () => needsPanel(ctx) }));
    if (flow.tourPending) launchPendingTour();
    return;
  }
  setOnboardingLockAttr(false); setDemoPreviewAttr(false);
  const project = S.project || {};
  const page = h("div", { class: "page home-page ov-page", "data-ui-target": "view.home" });
  // ARK Studio desktop app, local Home: a newer version (desktop-update.js).
  page.appendChild(desktopUpdateBanner());
  if (project.id === TUTORIAL_ID) page.appendChild(tutorialBanner(ctx));
  let syncStarterBtn = null;
  const starter = startPanel(ctx, { externalToggle: true, onToggle: (collapsed) => syncStarterBtn?.(collapsed) });
  const heroEl = heroCard(ctx, ov, {
    starterPanel: starter,
    onBindStarterSync: (fn) => { syncStarterBtn = fn; },
  });
  const topBarSlot = h("div", { class: "ov-feed-topbar-slot" });
  const needsHost = h("div", { class: "ov-needs-host" });
  const fullFeed = renderSimpleHome(ctx, ov, {
    scope: "project",
    embedded: true,
    topBarSlot,
    defaultLayout: "reading",
    layoutStorageKey: "ark.fullFeed.layout.v1",
    showAskAssistant: false,
    renderLinesView: () => needsPanel(ctx),
    onLayoutChange: (mode) => {
      needsHost.classList.toggle("is-feed-mode", mode !== "lines");
    },
  });
  needsHost.appendChild(fullFeed);
  page.append(...[
    ...withHomeSlot("home.top", [], ctx),
    ...withHomeSlot("home.hero", [h("div", { class: "ov-top" }, heroEl, pulsePanel(ctx, ov))], ctx),
    starter,
    monitorDeckPanel(ctx, ov),
    // New projects: the getting-started steps, under Connect your agent.
    checklistPanel(ctx, ov),
    topBarSlot,
    // What waits for you leads (the message center when home-flags.js is
    // on), in the same grid and breakpoints as before.
    h("div", { class: "ov-grid" },
      needsHost,
      h("div", { class: "ov-side" },
        pipelinePanel(ctx, ov),
        teamPanel(ctx, ov)),
      duePanel(ctx, ov),
      researchPanel(ctx, ov),
      homeSupportCard(ctx),
      activityPanel(ctx, ov)),
  ].filter(Boolean));
  host.appendChild(page);
  const desiredWin = getCurveWindow();
  const tsWin = ov?.runtime_pulse?.token_series?.window_label;
  const tcWin = ov?.runtime_pulse?.agents?.token_curve?.window_label;
  const payloadWin = normalizeCurveWindow(tsWin || tcWin || "1h");
  const winMismatch = Boolean(ov?.runtime_pulse) && (
    payloadWin !== desiredWin
    || (tsWin && normalizeCurveWindow(tsWin) !== desiredWin)
    || (tcWin && normalizeCurveWindow(tcWin) !== desiredWin)
  );
  if (winMismatch) {
    const syncKey = `${project.id || ""}:${desiredWin}:${ov.runtime_pulse.generated_at || ""}`;
    if (lastPulseWindowSyncKey !== syncKey) {
      lastPulseWindowSyncKey = syncKey;
      reloadHomePulse(ctx, { window: desiredWin, replaceDom: true });
    }
  }
}

const TUTORIAL_ID = "ark-demo";

// The getting-started card's state for this person and project
// (home-model.js checklistCard): started, completed, dismissed, expired.
function checklistKey(ctx) {
  return `ark.home.checklist:${ctx.S.session?.user || "local"}:${ctx.S.project?.id || ""}`;
}

function loadChecklistRecord(ctx) {
  try { return JSON.parse(localStorage.getItem(checklistKey(ctx)) || "null"); } catch { return null; }
}

function saveChecklistRecord(ctx, record) {
  try { localStorage.setItem(checklistKey(ctx), JSON.stringify(record)); } catch { /* storage unavailable */ }
}

function showChecklist(ctx) {
  saveChecklistRecord(ctx, restoreChecklist(loadChecklistRecord(ctx)));
  ctx.refresh();
}

// ------------------------------------------------------- getting started
// The steps to the first accepted result, each ticked from data ARK already
// has (home-model.js checklistItems).  Shown on new projects until closed, or
// for three days once every step is done (checklistCard).
function checklistPanel(ctx, ov) {
  const user = ctx.S.session?.user || "local";
  const mKey = `ark.home.checklistMilestones:${user}`;
  const loadMilestones = () => { try { return JSON.parse(localStorage.getItem(mKey) || "{}"); } catch { return {}; } };
  const markMilestone = (k) => { const m = { ...loadMilestones(), [k]: true }; try { localStorage.setItem(mKey, JSON.stringify(m)); } catch { /* ignore */ } };
  if (ctx.S.project?.demo) markMilestone("tutorial");
  const connection = agentConnection({ agents: ov?.agents });
  const sessionsCount = Number(ov?.sessions?.total ?? ctx.S.sessions?.length ?? 0) || 0;
  let guidanceCompleted = false; try { guidanceCompleted = readGuidance(localStorage, guidanceKey(user), isSimpleMode(user) ? "simple" : "full")?.status === "completed"; } catch { /* ignore */ }
  const setupConfirmed = isProjectSetupConfirmed(ctx.S._onboardingSetupState);
  const items = checklistItems({ stats: ctx.S.stats, connection, milestones: loadMilestones(), sessionsCount, assistantReady: Boolean(ov?.assistant?.ready), guidanceCompleted, setupConfirmed });
  const card = checklistCard({ project: ctx.S.project, stats: ctx.S.stats, items, record: loadChecklistRecord(ctx) });
  if (card.record && ov) saveChecklistRecord(ctx, card.record);
  if (!card.show) return null;
  const required = items.filter((item) => !item.optional);
  const done = required.filter((item) => item.done).length;
  const focus = (selector) => { const el = document.querySelector(selector); if (!el) return; el.hidden = false; el.classList.remove("collapsed"); el.scrollIntoView({ block: "start", behavior: "smooth" }); el.querySelector("button.primary, button.primary-btn")?.focus({ preventScroll: true }); };
  const hasIdea = (Number(ctx.S.stats?.by_type?.question) || 0) + (Number(ctx.S.stats?.by_type?.idea) || 0) > 0;
  const demoProj = (ctx.S.projects || []).find((p) => p?.demo) || null;
  const startStep = (id, fallback, mark = false) => () => { if (ctx.guidance?.startSequence) return ctx.guidance.startSequence(id, { onComplete: () => { if (mark) markMilestone(id); ctx.refresh?.(); } }); if (mark) markMilestone(id); fallback?.(); };
  const actions = {
    guide_tour: () => h("button", { class: "btn sm primary", type: "button", onclick: startStep("guide_tour", () => ctx.guidance?.start?.({ restart: true }), true) }, icon("play", "sm"), t("home.start.guide_tour.action")),
    project_setup: () => h("button", { class: "btn sm", type: "button", onclick: startStep("project_setup", () => focus(".start-panel"), false) }, icon("settings", "sm"), t("home.start.project_setup.action")),
    idea_team: () => h("button", { class: "btn sm", type: "button", "data-telemetry": hasIdea ? undefined : "action:create:new", "data-telemetry-variant": hasIdea ? undefined : "idea", onclick: startStep("idea_team", () => (hasIdea ? focus(".start-panel") : ctx.openCreate({ type: "idea" })), false) }, icon(hasIdea ? "copy" : "plus", "sm"), t(hasIdea ? "home.start.idea_team.start_action" : "home.start.idea_team.action")),
    review_first: () => h("button", { class: "btn sm", type: "button", onclick: startStep("review_first", () => focus(".needs-panel, .sf-feed-shell"), false) }, t("home.start.review_first.action")),
    tutorial: () => h("button", { class: "btn sm ghost", type: "button", onclick: startStep("tutorial", () => { if (demoProj && ctx.switchProject) ctx.switchProject(demoProj); else ctx.refresh?.(); }, true) }, t("home.start.tutorial.action")),
    assistant: () => h("button", { class: "btn sm ghost", type: "button", onclick: startStep("assistant", () => (ctx.openAssistantSidebar ? ctx.openAssistantSidebar() : ctx.navigate("chat")), true) }, t("home.start.assistant.action")),
    session: () => h("button", { class: "btn sm ghost", type: "button", onclick: startStep("session", () => (ctx.openSessionSidebar ? ctx.openSessionSidebar() : ctx.navigateWorkspace?.("execute", "sessions")), true) }, t("home.start.session.action")),
    mobile: () => h("button", { class: "btn sm ghost", type: "button", onclick: startStep("mobile", () => (ctx.openSettingsAt ? ctx.openSettingsAt("mobile") : ctx.navigate?.("settings")), true) }, t("home.start.mobile.action")),
  };
  const next = items.find((item) => !item.done && !item.optional);
  const foldKey = `${checklistKey(ctx)}:collapsed`;
  let collapsed = false; try { collapsed = localStorage.getItem(foldKey) === "1"; } catch { /* ignore */ }
  const panel = h("section", { class: `panel ov-checklist ${card.done ? "all-done" : ""} ${collapsed ? "is-collapsed" : ""}`.trim(), "aria-label": t("home.start.title"), dataset: { done: card.done ? "1" : "0" } });
  const toggleBtn = h("button", {
    class: "icon-btn ov-checklist-toggle", type: "button", "data-checklist-toggle": "1",
    "aria-expanded": collapsed ? "false" : "true", title: t(collapsed ? "settings.nav.expand" : "settings.nav.collapse"), "aria-label": t(collapsed ? "settings.nav.expand" : "settings.nav.collapse"),
    onclick: () => {
      collapsed = !collapsed; panel.classList.toggle("is-collapsed", collapsed);
      const lbl = t(collapsed ? "settings.nav.expand" : "settings.nav.collapse");
      toggleBtn.setAttribute("aria-expanded", collapsed ? "false" : "true"); toggleBtn.title = lbl; toggleBtn.setAttribute("aria-label", lbl);
      try { localStorage.setItem(foldKey, collapsed ? "1" : "0"); } catch { /* ignore */ }
    },
  }, icon("chevron", "sm"));
  const close = h("button", {
    class: "icon-btn ov-checklist-close", type: "button", title: t("home.start.hide"), "aria-label": t("home.start.hide"),
    onclick: () => { saveChecklistRecord(ctx, dismissChecklist(loadChecklistRecord(ctx))); ctx.refresh(); ctx.toast(t("home.start.hidden_toast"), "", { duration: 8000, action: { label: t("home.start.undo"), onClick: () => showChecklist(ctx) } }); },
  }, icon("x", "sm"));
  const pct = required.length ? Math.round((done / required.length) * 100) : 0;
  panel.append(
    panelHead(t("home.start.title"), h("span", { class: "ov-checklist-bar", "aria-hidden": "true" }, h("i", { style: `width:${pct}%` })), h("span", { class: "ov-checklist-count", dataset: { done: String(done), total: String(required.length) } }, card.done ? t("home.start.all_done") : t("home.start.count", { done, total: required.length })), toggleBtn, close),
    h("ol", { class: "ov-steps" }, items.map((item, index) => h("li", { class: `ov-step ${item.done ? "done" : ""} ${item === next ? "next" : ""}`.trim(), dataset: { step: item.id, done: item.done ? "1" : "0" } },
      h("span", { class: "ov-step-mark", "aria-hidden": "true" }, item.done ? icon("check", "sm") : String(index + 1)),
      h("span", { class: "ov-step-text" }, h("b", null, t(`home.start.${item.id}.title`), item.optional ? h("small", null, ` · ${t("home.start.optional")}`) : null), h("span", { class: "muted" }, t(`home.start.${item.id}.hint`))),
      actions[item.id]?.() || null))));
  loadSetupState().then((state) => {
    if (!panel.isConnected || !state) return;
    ctx.S._onboardingSetupState = state;
    const li = panel.querySelector('.ov-step[data-step="project_setup"]');
    if (!li) return;
    if (isProjectSetupConfirmed(state) && li.dataset.done !== "1") { markMilestone("project_setup"); ctx.refresh?.(); return; }
    if (!needsConfirm(state)) return;
    li.querySelector("button")?.remove(); li.querySelector(".ov-step-done")?.remove();
    li.appendChild(h("button", { class: "btn sm primary", type: "button", dataset: { setupReview: "" }, onclick: () => openSetupReview(state, () => ctx.refresh?.()) }, icon("check", "sm"), t("start.loop.approve_btn")));
  }).catch(() => {});
  return panel;
}

// ------------------------------------------------------- tutorial banner
// ARK Studio Demo: the chapters (units tagged tutorial:chapter) one click
// from Home instead of three levels down in Research > Topics > Story, in
// the UI language (lang:zh chapters in 中文, the English ones otherwise).
// A chapter opens in the Read view, where its links to other nodes work;
// the tutorial topic (tutorial:topic) shows every chapter as one graph.
function tutorialBanner(ctx) {
  const chips = h("div", { class: "tutorial-chapters" });
  const graphLink = h("button", { class: "btn sm ghost tutorial-graph-link", type: "button", hidden: true },
    icon("graph", "sm"), t("home.tutorial.graph"));
  const banner = h("section", { class: "panel tutorial-banner", "aria-label": t("home.tutorial.title") },
    h("div", { class: "tutorial-head" },
      h("span", { class: "tutorial-copy" },
        h("b", null, t("home.tutorial.title")),
        h("span", { class: "muted" }, t("home.tutorial.body"))),
      graphLink),
    chips);
  api.units({ tags: "tutorial:chapter", limit: 40, slim: 1 }).then((data) => {
    const chapters = tutorialChapters(data?.items || data?.units || [], getLang());
    if (!chapters.length || !banner.isConnected) return;
    chips.append(...chapters.map((unit, index) => h("button", {
      class: "pill tutorial-chip", type: "button", dataset: { unitRef: unit.uid }, title: `${unit.uid} · ${unit.title}`,
      onclick: () => ctx.openUnit(unit.uid, null, { readOnly: true, revealPane: true }),
    }, h("b", null, String(index)), " ", String(unit.title || "").split(/[:：]/)[0])));
  }).catch(() => { /* the banner still names the tutorial */ });
  api.units({ tags: "tutorial:topic", limit: 10, slim: 1 }).then((data) => {
    const topic = tutorialTopic(data?.items || data?.units || [], getLang());
    if (!topic || !banner.isConnected) return;
    graphLink.hidden = false;
    graphLink.dataset.topicRef = topic.uid;
    graphLink.onclick = () => ctx.openTopic(topic.uid);
  }).catch(() => { /* chapters only */ });
  return banner;
}

// Map with exactly these filters (everything else cleared).
function mapWith(ctx, filters) {
  ctx.navigate("map", null, filters);
}

function count(n) {
  return Number(n || 0).toLocaleString(getLang() === "zh" ? "zh-CN" : "en-US");
}

function panelHead(title, ...extra) {
  return h("div", { class: "panel-head" }, h("h3", null, title), ...extra);
}

function headLink(label, onclick, title = "") {
  return h("button", { class: "link", type: "button", onclick, title: title || undefined }, label);
}

function unavailable() {
  return h("div", { class: "empty sm" }, t("error.load"));
}

// --------------------------------------------------------------------- hero
function heroCard(ctx, ov, { starterPanel = null, simpleMode = false, pulseOpen = false, onBindStarterSync = null, onTogglePulse = null } = {}) {
  const S = ctx.S; const project = S.project || {}; const stats = S.stats || {};
  let starterBtn = null; let pulseBtn = null;
  if (simpleMode && onTogglePulse) { let open = Boolean(pulseOpen); const syncPulse = () => { pulseBtn.classList.toggle("is-open", open); pulseBtn.setAttribute("aria-expanded", open ? "true" : "false"); const lbl = t(open ? "overview.pulse_hide" : "overview.pulse_show"); pulseBtn.title = lbl; pulseBtn.setAttribute("aria-label", lbl); }; pulseBtn = h("button", { class: "ghost-btn hero-pulse-btn icon-only", type: "button", "data-hero-pulse-toggle": "1", onclick: () => { open = !open; syncPulse(); onTogglePulse(open); } }, icon("activity", "sm")); syncPulse(); }
  if (starterPanel) {
    const labelSpan = h("span", { class: "hero-starter-label" });
    const syncBtn = (collapsed) => {
      if (!starterBtn) return;
      const open = !collapsed;
      starterBtn.classList.toggle("is-open", open);
      starterBtn.setAttribute("aria-expanded", open ? "true" : "false");
      starterBtn.title = open ? t("start.hide") : t("start.show");
      labelSpan.textContent = t("overview.starter_btn");
    };
    starterBtn = h("button", {
      class: "ghost-btn hero-starter-btn",
      type: "button",
      "data-hero-starter-toggle": "1",
      onclick: () => starterPanel.toggleStarter?.(),
    }, icon("terminal", "sm"), labelSpan);
    syncBtn(starterPanel.isCollapsed?.() ?? false);
    onBindStarterSync?.(syncBtn);
  }
  return h("section", { class: "hero ov-head" },
    heroGraph(ctx, ov?.graph),
    h("div", { class: "hero-content" },
      h("div", { class: "hero-kicker" },
        h("span", { class: "dot" }), t("overview.hero_kicker"),
        project.demo ? h("span", { class: "demo-badge" }, t("common.demo")) : null),
      h("h1", { class: "ov-title" }, project.name || t("overview.project_fallback")),
      project.description ? h("p", { class: "hero-desc", title: project.description }, project.description) : null,
      h("div", { class: "hero-meta" },
        h("div", { class: "hero-meta-pills" },
          h("span", { class: "pill" }, `${count(stats.total)} ${t("overview.stats.total")}`),
          h("span", { class: "pill" }, `${count(stats.links)} ${t("common.links")}`),
          h("span", { class: "pill" }, `${count(stats.by_type?.claim)} ${typeLabel("claim")}`),
          h("span", { class: "pill" }, `${count(stats.by_type?.task)} ${typeLabel("task")}`)),
        h("div", { class: "hero-meta-sub" },
          h("span", { class: "muted" }, `${t("overview.updated")} ${relativeTime(project.updated || new Date().toISOString())}`),
          !simpleMode && ov?.graph ? h("span", { class: "dot-sep" }, "·") : null,
          !simpleMode && ov?.graph ? homeFilterLine(ctx, ov.graph) : null,
          checklistRestorable({ project, record: loadChecklistRecord(ctx) })
            ? h("button", { class: "link hero-start-link", type: "button", "data-show-checklist": "", onclick: () => showChecklist(ctx) },
              t("home.start.show"))
            : null)),
      h("div", { class: "hero-actions ov-actions" },
        simpleMode ? null : h("button", { class: "primary-btn hero-primary", type: "button", title: t("overview.open_map"), onclick: () => ctx.navigate("map") },
          icon("map", "sm"), h("span", null, t("overview.map_short"))),
        starterBtn,
        simpleMode ? null : h("button", { class: "ghost-btn hero-secondary", type: "button", title: t("overview.edit"), "aria-label": t("overview.edit"), onclick: () => editProject(ctx) },
          icon("edit", "sm"), h("span", { class: "hero-btn-label" }, t("overview.edit"))),
        h("button", { class: "ghost-btn hero-secondary", type: "button", "data-telemetry": "action:create:new", "data-telemetry-variant": "idea", title: t("ideas.capture"), "aria-label": t("ideas.capture"), onclick: () => ctx.openCreate({ type: "idea" }) }, icon("bulb", "sm"), h("span", { class: "hero-btn-label" }, t("ideas.capture"))),
        pulseBtn)));
}

// The header graph is built once per project and kept across Home renders:
// every live-sync change re-renders Home, and a new GraphView each time
// restarted the force layout and its per-frame redraw behind the page (on a
// machine without GPU compositing that alone held the main thread busy).
// A re-render moves the same canvas into the new header and passes the new
// data in place (setData remote: positions kept, only new nodes settle).
// The view parks itself while a dialog is open, the tab is hidden or the
// header is off the page (graph.js backdropParked).
let hero = null; // { graph, stage, project, key }

function dropHero() {
  try { hero?.graph.destroy(); } catch { /* noop */ }
  hero = null;
}

function heroKey(nodes, edges) {
  const end = (value) => (value && typeof value === "object" ? value.id : value);
  return `${nodes.map((n) => `${n.id}:${n.status || ""}`).join(",")}|${edges.map((e) => `${end(e.source)}>${end(e.target)}`).join(",")}`;
}

function heroGraph(ctx, data) {
  const host = h("div", { class: "hero-graph", "aria-hidden": "true", inert: true });
  const project = ctx.S.project?.id || "";
  if (!data?.nodes?.length) { if (hero?.project === project) dropHero(); return host; }
  // The server sends the nodes of the Home filter newest first
  // (home-filter-model.js); the header simulates at most heroBudget of them.
  // An older server sent every node: the best connected are kept.
  const { nodes, edges } = data.filter
    ? heroGraphSample(data.nodes, data.edges || [], heroBudget(data.filter))
    : backdropSample(data.nodes, data.edges || []);
  const key = heroKey(nodes, edges);
  if (hero && hero.project === project) {
    host.appendChild(hero.stage);
    if (hero.key !== key) {
      hero.key = key;
      hero.graph.setData(nodes, edges, { remote: true });
    }
    // The new header is on the page after this render: continue then.
    const graph = hero.graph;
    requestAnimationFrame(() => graph.wakeBackdrop());
    return host;
  }
  dropHero();
  const stage = h("div", { class: "hero-graph-stage" });
  host.appendChild(stage);
  // After the page's first paint: the header decoration never delays Home.
  requestAnimationFrame(() => setTimeout(() => {
    if (!stage.isConnected || hero) return;
    const graph = new GraphView(stage, {
      compact: true, readOnly: true, persistLayout: false, backdrop: true, backdropPresence: true,
    });
    graph.showLabels = false;
    graph.setData(nodes, edges);
    if (matchMedia("(prefers-reduced-motion: reduce)").matches) {
      graph.running = false;
      cancelAnimationFrame(graph.frame);
    }
    hero = { graph, stage, project, key };
  }));
  return host;
}

// -------------------------------------------------------------------- pulse
// Live Runtime Command Panel (T-0237 / T-0239): replaces static stat tiles
// with clickable Action Strip, Live Agent Activity (list / token-curve /
// timeline), Live GPU Queue (queue-list / gpu-curve / gpu-slots), and a
// collapsible 14-day rhythm footer.  heroCard and its backdrop remain intact.
function openSessionFromHome(ctx, id) {
  if (!id) return;
  const event = new CustomEvent(OPEN_AGENT_CONVERSATION, { detail: { to: "session", id }, cancelable: true });
  if (!window.dispatchEvent(event)) return;
  ctx.S.selectedSessionId = id;
  ctx.S.sessionThreadMode = "thread";
  if (ctx.navigateWorkspace) ctx.navigateWorkspace("execute", "sessions");
  else ctx.setTaskView?.("sessions");
}

function focusNeedsSection(ctx, kind) {
  const needsEl = document.querySelector(".needs-panel, .home-center");
  if (needsEl) {
    needsEl.scrollIntoView({ block: "start", behavior: "smooth" });
    const kindMap = {
      approval: "review",
      acceptance: "review",
      decision: "decision",
      replies: "reply",
      session: "session",
      assigned: "assigned",
    };
    const targetKind = kindMap[kind] || kind;
    const btn = needsEl.querySelector(`[data-kind="${targetKind}"], [data-center-kind="${targetKind}"], .hc-tab-${targetKind}`);
    if (btn && btn.getAttribute("aria-pressed") !== "true") btn.click();
    return;
  }
  const simpleFeed = document.querySelector("[data-simple-home]");
  if (simpleFeed) {
    const channelMap = {
      approval: "approval",
      acceptance: "acceptance",
      decision: "decision",
      replies: "comment",
      assigned: "assigned",
      session: "all",
    };
    const ch = channelMap[kind] || "all";
    const tabBtn = simpleFeed.querySelector(`[data-sf-channel="${ch}"]`);
    if (tabBtn) tabBtn.click();
    (simpleFeed.querySelector(".sf-feed-shell") || simpleFeed).scrollIntoView({ block: "start", behavior: "smooth" });
    return;
  }
  ctx.navigateWorkspace?.("research", "review");
}

// Merge live client-side Needs You state (when loaded) onto runtime_pulse so
// the top Action Strip and the Needs You panel below never disagree by even 1.
let latestOverviewCtx = null;
let lastPulseWindowSyncKey = "";
let pulseReloadSeq = 0;

async function reloadHomePulse(ctx, { window: win, fresh = false, replaceDom = false } = {}) {
  const reqProjectId = ctx?.S?.project?.id;
  if (!reqProjectId) return;
  const reqSeq = ++pulseReloadSeq;
  const pulseWindow = normalizeCurveWindow(win || getCurveWindow());
  const replaceMon = (ov) => document.querySelectorAll(".ov-page .ov-cmd.is-monitors").forEach((m) => { const n = monitorDeckPanel(ctx, ov); if (n) m.replaceWith(n); });
  try {
    if (win && !fresh && ctx?.S?.overview?.runtime_pulse) {
      const fast = await fetchTokenSeriesWindow(reqProjectId, pulseWindow);
      if (reqSeq !== pulseReloadSeq || ctx?.S?.project?.id !== reqProjectId) return;
      if (fast.supported && fast.tokenSeries) {
        ctx.S.overview.runtime_pulse = applyTokenSeriesToPulse(ctx.S.overview.runtime_pulse, fast.tokenSeries);
        lastPulseWindowSyncKey = "";
        if (replaceDom) replaceMon(ctx.S.overview);
        return { tokenSeries: fast.tokenSeries };
      }
    }
    const next = await api.overview({ noCache: true }, { ...homeFilterQuery(reqProjectId), pulse_window: pulseWindow });
    if (!next || reqSeq !== pulseReloadSeq || ctx?.S?.project?.id !== reqProjectId) return;
    lastPulseWindowSyncKey = "";
    ctx.S.overview = next;
    refreshHomeSummary(ctx);
    replaceMon(next);
  } catch { /* keep existing panel on transient failure */ }
}

function syncedRuntimePulse(ctx, ov) {
  const base = ov?.runtime_pulse;
  if (!base || !ctx?.S) return base;
  const projectId = ctx.S.project?.id || "";
  const fresh = needsNewKeys(ctx);
  if (!fresh) return base;
  const boardData = projectId ? cachedBoard(projectId) : null;
  const boardProj = (boardData?.projects || []).find((x) => x.id === projectId);
  const allowDoneSessions = Boolean(
    boardData?.session_prefs?.done_unread
    ?? sessionNotices(ctx)?.prefs?.done_unread
  );
  const liveSessions = boardProj
    ? (boardProj.groups?.session || []).filter((s) => allowDoneSessions || String(s?.state || "").toLowerCase() !== "done")
    : null;
  const entries = centerEntries({
    needs: ctx.S.needsYou || [],
    assigned: ctx.S.needsAssigned || [],
    replies: ctx.S.needsReplies || [],
    sessions: liveSessions || [],
    isNew: (item) => cardUnseen(cardKeys(item), fresh),
  });
  let approval = 0, approvalU = 0, acceptance = 0, acceptanceU = 0;
  let decision = 0, decisionU = 0, replies = 0, repliesU = 0;
  let assigned = 0, assignedU = 0, agent = 0, agentU = 0;
  for (const e of entries) {
    if (e.kind === "decision") {
      decision += 1;
      if (e.new) decisionU += 1;
    } else if (e.kind === "review") {
      if (reviewKindOf(e.data) === "approval") {
        approval += 1;
        if (e.new) approvalU += 1;
      } else {
        acceptance += 1;
        if (e.new) acceptanceU += 1;
      }
    } else if (e.kind === "reply") {
      replies += 1;
      if (e.new) repliesU += 1;
    } else if (e.kind === "assigned") {
      assigned += 1;
      if (e.new) assignedU += 1;
    } else if (e.kind === "session") {
      agent += 1;
      if (e.new) agentU += 1;
    }
  }
  const nbBase = base.needs_breakdown || {};
  if (liveSessions == null) {
    agent = Number(nbBase.agent) || 0;
    agentU = Number(nbBase.agent_unread ?? nbBase.agent) || 0;
  }
  const total = approval + acceptance + decision + replies + assigned + agent;
  const unread = approvalU + acceptanceU + decisionU + repliesU + assignedU + agentU;
  return {
    ...base,
    needs_breakdown: {
      ...nbBase,
      approval,
      approval_unread: approvalU,
      acceptance,
      acceptance_unread: acceptanceU,
      decision,
      decision_unread: decisionU,
      replies: repliesU,
      replies_unread: repliesU,
      replies_total: replies,
      assigned,
      assigned_unread: assignedU,
      agent,
      agent_unread: agentU,
      unread,
      total,
    },
  };
}

function pulsePanel(ctx, ov) {
  latestOverviewCtx = ctx;
  if (!ov) {
    const block = h("section", { class: "ov-cmd is-summary", "aria-label": t("home.pulse") });
    block.appendChild(unavailable());
    return block;
  }
  return runtimeCommandPanel(ctx, {
    pulse: syncedRuntimePulse(ctx, ov),
    ov,
    projectId: ctx.S.project?.id || "",
    compact: false,
    layout: "summary",
    trendEl: trend(ctx, ov),
    onOpenSession: (id) => openSessionFromHome(ctx, id),
    onOpenSessions: () => (ctx.navigateWorkspace ? ctx.navigateWorkspace("execute", "sessions") : ctx.setTaskView?.("sessions")),
    onOpenUnit: (uid) => ctx.openUnit?.(uid),
    onOpenGpu: () => ctx.navigateWorkspace?.("execute", "gpu"),
    onOpenDevices: () => ctx.navigateWorkspace?.("execute", "resources"),
    onOpenDeviceSettings: () => (ctx.openSettingsAt ? ctx.openSettingsAt("mobile") : ctx.navigateWorkspace?.("execute", "resources")),
    onOpenReview: (kind) => focusNeedsSection(ctx, kind),
    onOpenMap: (filters) => (filters ? mapWith(ctx, filters) : ctx.navigate("map")),
    onLaunchSession: () => ctx.openSessionLaunch?.(),
    onTokenSeriesUpdated: (ts) => { if (ctx.S?.overview?.runtime_pulse) ctx.S.overview.runtime_pulse = applyTokenSeriesToPulse(ctx.S.overview.runtime_pulse, ts); },
    onRefreshPulse: (opts) => reloadHomePulse(ctx, opts),
  });
}

function monitorDeckPanel(ctx, ov) {
  if (!ov) return null;
  return runtimeCommandPanel(ctx, {
    pulse: syncedRuntimePulse(ctx, ov),
    ov,
    projectId: ctx.S.project?.id || "",
    compact: false,
    layout: "monitors",
    onOpenSession: (id) => openSessionFromHome(ctx, id),
    onOpenSessions: () => (ctx.navigateWorkspace ? ctx.navigateWorkspace("execute", "sessions") : ctx.setTaskView?.("sessions")),
    onOpenUnit: (uid) => ctx.openUnit?.(uid),
    onOpenGpu: () => ctx.navigateWorkspace?.("execute", "gpu"),
    onOpenDevices: () => ctx.navigateWorkspace?.("execute", "resources"),
    onOpenDeviceSettings: () => (ctx.openSettingsAt ? ctx.openSettingsAt("mobile") : ctx.navigateWorkspace?.("execute", "resources")),
    onOpenReview: (kind) => focusNeedsSection(ctx, kind),
    onOpenMap: (filters) => (filters ? mapWith(ctx, filters) : ctx.navigate("map")),
    onLaunchSession: () => ctx.openSessionLaunch?.(),
    onTokenSeriesUpdated: (ts) => { if (ctx.S?.overview?.runtime_pulse) ctx.S.overview.runtime_pulse = applyTokenSeriesToPulse(ctx.S.overview.runtime_pulse, ts); },
    onRefreshPulse: (opts) => reloadHomePulse(ctx, opts),
  });
}

function kpiTile({ key, ic, value, delta, worse, tone = "", sub = "", label = "", onclick }) {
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
function trend(ctx, ov) {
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

// One meter segment; empty ones are left out so the 2 px gaps stay even.
function seg(kind, n, total) {
  return n ? h("span", { class: `seg ${kind}`, style: { width: `${percent(n, total)}%` } }) : null;
}

function barPct(value, max) {
  if (!value) return 0;
  return Math.max(8, Math.round((value / max) * 100));
}

// ---------------------------------------------------------------- pipeline
// Where is the work? Each node contributes to one status segment.
function pipelinePanel(ctx, ov) {
  const stats = ctx.S.stats || {};
  const stages = ov?.stages || stats.stages || [];
  const panel = h("section", { class: "panel ov-pipeline" },
    panelHead(t("overview.stages"), headLink(t("home.open_map"), () => ctx.navigate("map"))));
  const rows = h("div", { class: "ov-stages" });
  for (const stage of stages) {
    const total = stage.count || 0;
    const done = stage.done || 0;
    const active = stage.active || 0;
    const review = stage.review || 0;
    const tip = t("home.stage_tip", { done, count: total, active, review, blocked: stage.blocked || 0 });
    rows.appendChild(h("button", {
      class: `ov-stage ${total ? "" : "is-empty"}`.trim(), type: "button", dataset: { stage: stage.id, count: String(total) },
      title: `${t(`stage.${stage.id}`)} · ${tip}`,
      onclick: () => mapWith(ctx, { types: stage.types || [], statuses: [...OPEN, "done"] }),
    },
      h("span", { class: "ov-stage-name" }, icon(STAGE_ICONS[stage.id] || "layers", "sm"), t(`stage.${stage.id}`)),
      h("span", { class: "ov-meter", "aria-hidden": "true" },
        seg("done", done, total), seg("active", active, total), seg("review", review, total), seg("blocked", stage.blocked, total)),
      h("span", { class: "ov-stage-n" }, h("b", null, count(done)), `/${count(total)}`)));
  }
  panel.append(rows, h("div", { class: "ov-meter-key" },
    h("span", null, h("i", { class: "seg done" }), t("status.done")),
    h("span", null, h("i", { class: "seg active" }), t("status.active")),
    h("span", null, h("i", { class: "seg review" }), t("status.review")),
    h("span", null, h("i", { class: "seg blocked" }), t("status.blocked")),
    h("span", null, h("i", { class: "seg rest" }), t("home.other_open"))));
  return panel;
}

// -------------------------------------------------------------------- team
// Who is doing what?  Open work per effective assignee.
function teamPanel(ctx, ov) {
  const panel = h("section", { class: "panel ov-team" }, panelHead(t("home.team")));
  if (!ov) { panel.appendChild(unavailable()); return panel; }
  const me = String(ov.me || currentUsername() || "").toLowerCase();
  const members = [...(ov.members || [])].sort((a, b) =>
    (b.username.toLowerCase() === me) - (a.username.toLowerCase() === me) || b.open - a.open);
  const un = ov.unassigned || {};
  if (!members.length && !un.open) {
    panel.appendChild(h("div", { class: "empty sm" }, t("home.team_empty")));
    return panel;
  }
  const table = h("div", { class: "ov-team-rows", role: "table", "aria-label": t("home.team") },
    h("div", { class: "ov-team-row head", role: "row" },
      h("span", { role: "columnheader" }),
      h("span", { role: "columnheader" }, t("home.col.open")),
      h("span", { role: "columnheader" }, t("home.col.active")),
      h("span", { role: "columnheader" }, t("home.col.review")),
      h("span", { role: "columnheader" }, t("home.col.overdue"))));
  const row = (who, data, avatar, name, filters, extra = "") => h("button", {
    class: `ov-team-row ${extra}`.trim(), type: "button", role: "row", dataset: { assignee: who, open: String(data.open || 0) },
    title: t("home.member_title", { name: typeof name === "string" ? name : who }),
    onclick: () => mapWith(ctx, filters),
  },
    h("span", { class: "ov-who", role: "cell" }, avatar, h("span", { class: "ov-who-name" }, name)),
    h("span", { class: "n", role: "cell" }, count(data.open)),
    h("span", { class: "n", role: "cell" }, count(data.active)),
    h("span", { class: `n ${data.review ? "hl" : ""}`.trim(), role: "cell" }, count(data.review)),
    h("span", { class: `n ${data.overdue ? "bad" : ""}`.trim(), role: "cell" }, count(data.overdue)));
  const LIMIT = 5;
  for (const m of members.slice(0, LIMIT)) {
    const isMe = m.username.toLowerCase() === me;
    const label = displayName(m.username) + (isMe ? ` (${t("common.you")})` : "");
    table.appendChild(row(m.username, m, userAvatar(m.username, { size: "xs" }), label,
      { assignees: [m.username], statuses: OPEN }, m.member ? "" : "former"));
  }
  if (un.open) {
    table.appendChild(row("none", un, h("span", { class: "user-avatar xs ov-none" }, "–"), t("home.unassigned"),
      { assignees: ["none"], statuses: OPEN }, "unassigned"));
  }
  panel.appendChild(table);
  if (members.length > LIMIT) {
    panel.appendChild(h("div", { class: "ov-more muted" }, t("home.more_members", { n: members.length - LIMIT })));
  }
  return panel;
}

// --------------------------------------------------------- due & blocked
function duePanel(ctx, ov) {
  const panel = h("section", { class: "panel ov-due home-due" },
    panelHead(t("home.due"), headLink(t("home.kpi.overdue"), () => mapWith(ctx, { timeMode: "overdue" }))));
  if (!ov) { panel.appendChild(unavailable()); return panel; }
  const due = ov.due || {};
  const blocked = ov.blocked || {};
  // Expiring agent tokens, GPU time limits and long reviews come from the
  // same read as the Board's "Due soon" (support-panel.js).
  const other = homeDeadlines(ctx);
  if (!due.overdue_total && !due.soon_total && !blocked.total) {
    panel.append(h("div", { class: "empty sm" }, t("home.no_due")), other);
    return panel;
  }
  const today = ov.today;
  const group = (key, label, n, items, detail) => (n ? h("div", { class: `ov-group ${key}`, dataset: { group: key } },
    h("div", { class: "ov-group-head" }, h("span", null, label), h("b", null, count(n))),
    items.map((u) => unitRow(ctx, u, detail(u)))) : null);
  // A group with nothing in it is null; DOM append() would print "null".
  panel.append(...[
    group("overdue", t("home.kpi.overdue"), due.overdue_total, (due.overdue || []).slice(0, 3),
      (u) => h("span", { class: "overdue" }, t("home.days_late", { n: daysBetween(u.end_at, today) }))),
    group("soon", t("home.next_7"), due.soon_total, (due.soon || []).slice(0, 3),
      (u) => (u.end_at === today ? t("home.due_today") : t("home.due_in", { n: daysBetween(today, u.end_at) }))),
    group("blocked", t("home.kpi.blocked"), blocked.total, (blocked.items || []).slice(0, 3), blockerText),
    other,
  ].filter(Boolean));
  return panel;
}

function blockerText(unit) {
  const b = (unit.blockers || []).find((x) => x.status !== "done") || (unit.blockers || [])[0];
  if (!b) return t("home.no_blocker");
  return h("span", { title: `${b.uid} · ${b.title}` },
    t(b.relation === "blocks" ? "home.blocked_by" : "home.waits_on", { uid: b.uid }));
}

function daysBetween(a, b) {
  if (!a || !b) return 0;
  return Math.max(0, Math.round((Date.parse(`${b}T00:00:00Z`) - Date.parse(`${a}T00:00:00Z`)) / 86400000));
}

function unitRow(ctx, unit, detail) {
  const who = unit.assignee_effective;
  return h("button", {
    class: "ov-row", type: "button", dataset: { unitRef: unit.uid },
    title: `${unit.uid} · ${unit.title}`,
    onclick: () => ctx.openUnit(unit.uid),
  },
    h("span", { class: "ov-uid" }, unit.uid),
    h("span", { class: "ov-row-title" }, unit.title),
    detail ? h("span", { class: "ov-row-d" }, detail) : null,
    who ? userAvatar(who, { size: "xs" }) : null);
}

// ---------------------------------------------------------------- research
function researchPanel(ctx, ov) {
  const panel = h("section", { class: "panel ov-research" },
    panelHead(t("home.research"), headLink(t("action.see_all"), () => mapWith(ctx, { types: ["question", "claim", "evidence", "experiment"] }))));
  if (!ov) { panel.appendChild(unavailable()); return panel; }
  const r = ov.research || {};
  const q = r.questions || {};
  const c = r.claims || {};
  const x = r.experiments || {};
  if (!q.total && !c.total && !x.total) {
    panel.appendChild(h("div", { class: "empty sm" }, t("home.research_empty")));
    return panel;
  }
  const xs = x.by_status || {};
  const stat = (key, value, label, sub, onclick) => h("button", {
    class: "ov-rstat", type: "button", dataset: { research: key, count: String(value ?? 0) }, onclick,
  }, h("b", null, count(value)), h("span", null, label), sub ? h("small", null, sub) : null);
  panel.appendChild(h("div", { class: "ov-rstats" },
    stat("questions", q.open, t("home.open_questions"), t("home.of_total", { n: q.total || 0 }),
      () => mapWith(ctx, { types: ["question"], statuses: OPEN })),
    stat("claims", c.supported, t("home.claims_supported"), t("home.of_total", { n: c.total || 0 }),
      () => mapWith(ctx, { types: ["claim"] })),
    stat("experiments", (xs.active || 0) + (xs.open || 0) + (xs.review || 0), t("home.experiments_running"),
      t("home.of_total", { n: x.total || 0 }), () => mapWith(ctx, { types: ["experiment"] }))));
  if (c.total) {
    const lacking = c.lacking || 0;
    panel.appendChild(h("div", {
      class: "ov-claims", role: "img",
      "aria-label": t("home.claims_aria", { s: c.supported || 0, x: c.contested || 0, l: lacking }),
    },
      h("span", { class: "ov-meter" },
        seg("done", c.supported, c.total), seg("blocked", c.contested, c.total)),
      h("span", { class: "ov-claims-key" },
        h("span", null, h("i", { class: "seg done" }), t("home.supported", { n: c.supported || 0 })),
        c.contested ? h("span", null, h("i", { class: "seg blocked" }), t("home.contested", { n: c.contested })) : null,
        h("span", null, h("i", { class: "seg rest" }), t("home.lacking", { n: lacking })))));
  }
  const items = c.lacking_items || [];
  if (items.length) {
    panel.appendChild(h("div", { class: "ov-group lacking", dataset: { group: "lacking" } },
      h("div", { class: "ov-group-head" }, h("span", null, t("home.lacking_title")), h("b", null, count(c.lacking_open))),
      items.slice(0, 3).map((u) => unitRow(ctx, u, statusLabel(u.status)))));
  } else if (x.total) {
    panel.appendChild(h("div", { class: "ov-chips" }, Object.entries(xs).map(([status, n]) => h("button", {
      class: "pill", type: "button", onclick: () => mapWith(ctx, { types: ["experiment"], statuses: [status] }),
    }, `${statusLabel(status)} ${n}`))));
  }
  return panel;
}

// ----------------------------------------------------------------- running
// What is running?  Agent sessions of this project and the GPU queue.
// ---------------------------------------------------------------- activity
function activityPanel(ctx, ov) {
  const items = (ov?.activity || ctx.S.activity || []).slice(0, 14);
  const panel = h("section", { class: "panel ov-activity home-activity" }, panelHead(t("overview.recent")));
  if (!items.length) {
    panel.appendChild(h("div", { class: "empty sm" }, t("inspector.no_activity")));
    return panel;
  }
  const groups = new Map();
  for (const item of items) {
    const key = localDay(item.at);
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(item);
  }
  const list = h("div", { class: "ov-feed" });
  const rowsEl = [];
  for (const [day, rows] of groups) {
    rowsEl.push(h("div", { class: "ov-feed-day" }, dayLabel(day)));
    for (const item of rows) {
      const ref = item.unit_uid;
      rowsEl.push(h(ref ? "button" : "div", {
        class: "ov-feed-row", type: ref ? "button" : undefined, dataset: ref ? { unitRef: ref } : {},
        title: fmtDateTime(item.at),
        onclick: ref ? () => ctx.openUnit(ref) : undefined,
      },
        h("span", { class: "ov-feed-time" }, timeOf(item.at)),
        h("span", { class: "ov-feed-txt" },
          h("b", null, actorEl(ctx, item.actor, item)), " ", logLabel(item.action), " ",
          ref ? h("span", { class: "ov-uid" }, ref) : null,
          item.unit_title ? ` ${item.unit_title}` : "")));
    }
  }
  // Grows with the page; the older rows fold (no inner scroll, T-0165).
  appendFolded(list, rowsEl, { limit: 8, key: "home-activity" });
  panel.appendChild(list);
  return panel;
}

function localDay(iso) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

function dayLabel(day) {
  const now = new Date();
  const today = localDay(now.toISOString());
  const y = new Date(now); y.setDate(now.getDate() - 1);
  if (day === today) return t("home.today");
  if (day === localDay(y.toISOString())) return t("home.yesterday");
  return fmtDate(day);
}

function timeOf(iso) {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

function editProject(ctx) {
  const name = h("input", { class: "input", value: ctx.S.project?.name || "" });
  const desc = h("textarea", { class: "textarea", style: { minHeight: "70px" }, value: ctx.S.project?.description || "" });
  const modal = openModal({
    title: t("overview.edit"),
    body: h("div", null,
      h("div", { class: "field" }, h("label", null, t("project.name")), name),
      h("div", { class: "field" }, h("label", null, t("project.desc")), desc)),
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: t("action.save"), primary: true,
        onClick: async () => {
          try {
            const data = await api.updateProject({ name: name.value.trim(), description: desc.value.trim() });
            ctx.applyProject(data);
            modal.close();
            toast(t("toast.saved"), "ok");
          } catch (err) { toast(err.message, "err"); return false; }
        },
      },
    ],
  });
}

// ------------------------------------------------------------- needs you
// Units waiting on the human (server: Store.needs_you): `review` = finished,
// waiting to be accepted; open `decision` = a question only the user answers.
// The row, filters and dialogs are shared with Research › Review (needs-ui.js).
// The panel Home shows for what waits for you: the message center, or the
// classic Needs you list when home-flags.js is off.
function needsPanel(ctx, extraOpts = {}) {
  if (!homeIsBoard()) return needsYouPanel(ctx, ctx.S.needsYou || []);
  refreshScheduleFailing(ctx);
  return homeCenterPanel(ctx, {
    lead: [
      setupNeedsRow({ onShown: () => {}, onChange: () => ctx.refresh?.() }),
      scheduleFailingRows(ctx),
    ],
    ...extraOpts,
  });
}

function needsYouPanel(ctx, all) {
  const projectKey = needsProjectKey(ctx);
  needsRowFresh = needsNewKeys(ctx);
  const expandedByProject = ctx.S.homeNeedsExpanded ||= {};
  if (!(projectKey in expandedByProject)) {
    try { expandedByProject[projectKey] = localStorage.getItem(`ark.needsExpanded:${projectKey}`) === "1"; }
    catch { expandedByProject[projectKey] = false; }
  }
  let expanded = expandedByProject[projectKey];
  // Items assigned to me first; otherwise the server order (decisions, newest).
  const me = String(ctx.S.overview?.me || currentUsername() || "").toLowerCase();
  const mine = (item) => Boolean(me) && String(item.assignee_effective || "").toLowerCase() === me;
  const sorted = sortMineFirst(all, me);
  const filter = needsFilterFor(ctx, projectKey);
  const facets = needsFacets(sorted);
  const items = filterNeeds(sorted, filter);
  const filtered = needsFilterActive(filter);
  const kinds = {};
  for (const item of items) kinds[needsKind(item)] = (kinds[needsKind(item)] || 0) + 1;
  const oldest = items.reduce((min, item) => (!min || (item.updated_at && item.updated_at < min) ? item.updated_at : min), "");
  const mineCount = items.filter(mine).length;
  const summary = items.length ? h("span", { class: "needs-summary" },
    Object.entries(kinds).map(([kind, n]) => h("span", { class: `needs-sum kind-${kind}`, dataset: { kind, n: String(n) } },
      h("b", null, String(n)), " ", t(`needs.kind.${kind}`))),
    mineCount ? h("span", { class: "needs-sum mine", dataset: { mine: String(mineCount) } },
      t("home.needs_mine", { n: mineCount })) : null,
    oldest ? h("span", { class: "needs-sum age", title: fmtDateTime(oldest) },
      t("home.needs_oldest", { age: relativeTime(oldest) })) : null) : null;
  const acceptable = bulkAcceptable(items);
  // By line (default) or one list, remembered per person and project
  // (shared with Research › Review).
  const hasLines = sorted.some((item) => itemBranches(item).length);
  const layout = storedNeedsLayout(ctx);
  if (hasLines) refreshBranches(ctx);
  const layoutToggle = hasLines ? needsLayoutToggle(ctx, () => panel.replaceWith(needsYouPanel(ctx, all))) : null;
  // Header actions are plain links, like every other Home panel.
  const panel = h("section", { class: "panel needs-panel", "aria-label": t("needs.title") },
    h("div", { class: "panel-head" },
      h("h3", { title: t("needs.hint") }, t("needs.title"),
        items.length ? headCount(ctx, items, sorted, filtered) : h("span", { class: "needs-count zero" }, "0")),
      summary,
      h("span", { class: "needs-head-actions" },
        layoutToggle,
        acceptable.length > 1 ? h("button", {
          class: "link needs-bulk", type: "button", dataset: { n: String(acceptable.length) },
          onclick: () => bulkAcceptDialog(ctx, acceptable),
        }, t("needs.bulk_accept")) : null,
        h("button", {
          class: "link needs-view-all", type: "button", title: t("needs.view_all_title"),
          onclick: () => ctx.navigateWorkspace("research", "review"),
        }, t("needs.view_all")))));
  // A setup layer waiting for this user's confirmation leads the list
  // (filled in once the setup state arrives; not a unit, so not filtered).
  panel.appendChild(setupNeedsRow({
    onShown: () => {
      const n = panel.querySelector(".needs-count");
      if (n && !filtered) { n.textContent = String(items.length + 1); n.classList.remove("zero"); }
      if (!sorted.length) panel.querySelector(":scope > .empty")?.remove();
    },
    onChange: () => ctx.refresh?.(),
  }));
  // Scheduled Assistant tasks whose last run failed.
  refreshScheduleFailing(ctx);
  const failing = scheduleFailingRows(ctx);
  if (failing) panel.appendChild(failing);
  // Units others assigned to the person, before what waits for review.
  const assigned = assignedSection(ctx);
  if (assigned) panel.appendChild(assigned);
  // Replies to the person's comments.
  const replies = repliesSection(ctx);
  if (replies) panel.appendChild(replies);
  // Sessions that finished a turn with questions for the person.
  const questions = agentQuestionsSection(ctx);
  if (questions) panel.appendChild(questions);
  const setFilter = (next) => {
    saveNeedsFilter(ctx, projectKey, next);
    panel.replaceWith(needsYouPanel(ctx, all));
  };
  if (sorted.length) panel.appendChild(needsFilterBar(facets, filter, setFilter, { foldKey: `needs:${projectKey}` }));
  if (!items.length) {
    if (!sorted.length) watchNeedsSeen(ctx, panel, null, [], { filtered: false });
    if ((assigned || replies || questions) && !sorted.length) return panel;
    panel.appendChild(h("div", { class: "empty sm" }, sorted.length ? t("needs.filter.empty") : t("needs.empty"),
      sorted.length ? h("button", { class: "link needs-filter-clear", type: "button",
        onclick: () => { closeNeedsFilters(); setFilter(normalizeNeedsFilter({})); } }, t("filters.clear")) : null));
    return panel;
  }
  if (layout === "branch" && items.some((item) => itemBranches(item).length)) {
    panel.appendChild(branchNeedsList(ctx, panel, projectKey, items, filtered));
    return panel;
  }
  const list = h("div", { class: "needs-list" });
  panel.appendChild(list);
  // Rows are built when shown: the first NEEDS_LIMIT, and after "Show all"
  // the rest as the list is scrolled (progressive-list.js).  A row whose
  // item did not change is the same element as in the previous render (live
  // sync re-renders Home on every change), so its thumbnails are not loaded
  // again.
  // One card per item, per delivery of several units, per review group.
  const entries = groupNeeds(items);
  const row = (entry) => homeNeedsRow(ctx, projectKey, entry);
  list.append(...entries.slice(0, NEEDS_LIMIT).map(row));
  const rest = entries.slice(NEEDS_LIMIT);
  const shownRest = ctx.S.homeNeedsShown ||= {};
  let stop = null;
  const showRest = () => {
    stop?.();
    stop = fillProgressively(list, rest, row, {
      initial: NEEDS_CHUNK, chunk: NEEDS_CHUNK, previous: shownRest[projectKey] || 0,
      onCount: (n) => { shownRest[projectKey] = n; },
    });
  };
  const hideRest = () => {
    stop?.();
    stop = null;
    shownRest[projectKey] = 0;
    while (list.children.length > NEEDS_LIMIT) list.lastElementChild.remove();
  };
  pruneNeedsRows(projectKey, entries);
  watchNeedsSeen(ctx, panel, list, entries, { filtered });
  if (rest.length) {
    const more = h("button", { class: "link needs-toggle", type: "button", "aria-expanded": String(expanded),
      dataset: { open: expanded ? "1" : "0" } }, expanded ? t("needs.show_less") : t("needs.show_all", { n: items.length }));
    more.onclick = () => {
      expanded = !expanded;
      expandedByProject[projectKey] = expanded;
      try { localStorage.setItem(`ark.needsExpanded:${projectKey}`, expanded ? "1" : "0"); } catch { /* storage unavailable */ }
      if (expanded) showRest(); else hideRest();
      more.dataset.open = expanded ? "1" : "0";
      more.setAttribute("aria-expanded", String(expanded));
      more.textContent = expanded ? t("needs.show_less") : t("needs.show_all", { n: items.length });
    };
    panel.appendChild(more);
    if (expanded) showRest();
  }
  return panel;
}

// Needs you by line: a tree of lines (needs-model.js groupNeedsTree),
// each with its head (status, last activity, count, topic) and its first
// BRANCH_LIMIT cards; "Show all" opens one section.  Review groups and the
// automatic delivery cards stay as they are inside a section.
const BRANCH_LIMIT = 3;

function branchNeedsList(ctx, panel, projectKey, items, filtered) {
  const tree = groupNeedsTree(items, branchesData(ctx)?.items || []);
  const open = ((ctx.S.homeNeedsBranchOpen ||= {})[projectKey] ||= {});
  const shown = [];
  const hidden = [];
  const sections = [];
  const rerender = () => panel.replaceWith(needsYouPanel(ctx, ctx.S.needsYou || []));
  const cards = (section) => {
    sections.push(section);
    const entries = groupNeeds(section.items);
    const expanded = Boolean(open[section.key]);
    const visible = expanded ? entries : entries.slice(0, BRANCH_LIMIT);
    shown.push(...visible);
    hidden.push(...entries.slice(visible.length));
    const list = h("div", { class: "needs-list" }, visible.map((entry) => {
      const extra = entry.kind === "item" ? section.extra[entry.item.uid] || [] : [];
      return homeNeedsRow(ctx, projectKey, entry, extra);
    }));
    if (entries.length <= BRANCH_LIMIT) return list;
    return h("div", null, list, h("button", {
      class: "link needs-toggle", type: "button", "aria-expanded": String(expanded),
      onclick: (ev) => {
        open[section.key] = !expanded;
        preserveLineFoldScroll({ anchorEl: ev.currentTarget?.closest?.(".needs-branch")?.querySelector?.(".needs-branch-head") || null, containerEl: panel, containerSelector: ".needs-panel", focusBranchKey: section.key, rerender });
      },
    }, expanded ? t("needs.show_less") : t("needs.show_all", { n: entries.length })));
  };
  const wrap = h("div", { class: "needs-branches" }, lineFoldBar(ctx, tree, rerender), lineTreeSections(ctx, tree, { cards, rerender }));
  registerLineTree(wrap, ctx, tree, rerender);
  const all = [...shown, ...hidden];
  const extraOf = new Map();
  for (const section of sections) for (const item of section.items) extraOf.set(item, section.extra[item.uid] || []);
  pruneNeedsRows(projectKey, all, (entry) => (entry.kind === "item" ? extraOf.get(entry.item) || [] : []));
  watchNeedsSeen(ctx, panel, null, all, { filtered, shownCount: () => shown.length });
  return wrap;
}

// The panel's count: orange while an item is not opened yet, grey once all
// were opened in the node details; "12/32" when a filter hides some.
function headCount(ctx, items, sorted, filtered) {
  if (!needsNewKeys(ctx)) refreshNeedsNew(ctx);
  const el = countBubbleEl(ctx, items.length, items);
  if (filtered) {
    el.textContent = `${items.length}/${sorted.length}`;
    el.title = `${t("needs.filter.shown", { n: items.length, total: sorted.length })} · ${el.title}`;
  }
  return el;
}

// Rows shown before "Show all"; rows built at a time after it.
const NEEDS_LIMIT = 4;
const NEEDS_CHUNK = 20;
// Needs-you rows kept across Home renders, by everything the row shows.
const needsRowCache = new Map();

function itemKey(item) {
  return [item.uid, item.updated_at, item.status, item.type, item.title, item.kind,
    item.excerpt_plain || item.excerpt || "", item.comments, item.comments_open, item.assignee_effective, item.own_media,
    (item.media || []).map((m) => m.id), item.review_round, item.review_note, item.review_changes,
    item.review_prev, item.review_focus, item.round, (item.members || []).map(itemKey)];
}

// An entry of needs-model.js groupNeeds: one item or a delivery group;
// `extra`: the other lines shown as "+name" in a list by line (null: flat).
function needsRowKey(projectKey, entry, extra = null) {
  // The unseen dot is part of the row: a row is rebuilt when it changes.
  const fresh = needsRowFresh;
  const unseen = (entry.kind === "group" ? entry.members : [entry.item]).flatMap((item) => cardKeys(item)).map((k) => Boolean(fresh?.has(k)));
  return JSON.stringify([projectKey, entry.kind === "group" ? entry.members.map(itemKey) : itemKey(entry.item),
    entry.kind === "item" ? entry.item.branches || [] : [], extra, unseen]);
}
let needsRowFresh = null;

function homeNeedsRow(ctx, projectKey, entry, extra = null) {
  const key = needsRowKey(projectKey, entry, extra);
  let row = needsRowCache.get(key);
  if (!row) {
    row = needsEntryCard(ctx, entry, extra ? { lines: extra, plus: true } : {});
    needsRowCache.set(key, row);
  }
  return row;
}

// Forget rows of entries that left the list (or changed).
function pruneNeedsRows(projectKey, entries, extraOf = () => null) {
  const live = new Set(entries.map((entry) => needsRowKey(projectKey, entry, extraOf(entry))));
  for (const key of needsRowCache.keys()) if (!live.has(key)) needsRowCache.delete(key);
}

// Home's summary panel (the pulse card above the feed) after a live update.
export function refreshHomeSummary(ctx) {
  if (!ctx || ctx.base || !ctx.S?.overview) return;
  const host = document.querySelector(".ov-top > .ov-cmd.is-summary");
  if (!host) return;
  const next = pulsePanel(ctx, ctx.S.overview);
  if (host.hidden || host.parentElement?.classList.contains("is-single")) next.hidden = true;
  host.replaceWith(next);
}

// After an accept / send back / comment: redraw only this panel, keeping the
// row the user was looking at in place (no route change, no jump).
document.addEventListener(NEEDS_CHANGED, (event) => {
  // Home's own panel only: Research › Review and the board across projects
  // (a project's ctx with `base`) draw theirs.
  const panel = document.querySelector(".ov-grid > .needs-panel, .sf-body > .needs-panel");
  const ctx = event.detail?.ctx;
  if (!panel || !ctx || ctx.base) return;
  refreshHomeSummary(ctx);
  const ROWS = ".hc-item, .needs-row:not([hidden])";
  const refOf = (row) => row.dataset.key || row.dataset.unitRef;
  const focusKey = document.activeElement?.closest?.(".hc-item")?.dataset.key || "";
  const anchors = [...panel.querySelectorAll(ROWS)].map((row) => ({
    ref: refOf(row), top: row.getBoundingClientRect().top, bottom: row.getBoundingClientRect().bottom,
  })).filter((row) => row.bottom > 58 && row.top < innerHeight);
  const replacement = needsPanel(ctx, { _preserveOrder: true });
  panel.replaceWith(replacement);
  if (focusKey) replacement.querySelector(`.hc-item[data-key="${CSS.escape(focusKey)}"]`)?.focus({ preventScroll: true });
  const rows = [...replacement.querySelectorAll(ROWS)].map((row) => Object.assign(row, { _ref: refOf(row) }));
  const anchor = anchors.find((item) => rows.some((row) => row._ref === item.ref));
  if (anchor) {
    const row = rows.find((item) => item._ref === anchor.ref);
    window.scrollBy({ top: row.getBoundingClientRect().top - anchor.top, behavior: "instant" });
  }
});

window.addEventListener(REVIEW_SEEN, () => refreshHomeSummary(latestOverviewCtx));
window.addEventListener("ark:myboard", (event) => {
  if (hasMountedReadingOrWaterfallFeed()) return;
  const pid = latestOverviewCtx?.S?.project?.id;
  if (pid && (!event.detail?.project || event.detail.project === pid)) {
    refreshHomeSummary(latestOverviewCtx);
  }
});
window.addEventListener("ark:session-prefs-changed", () => {
  if (latestOverviewCtx) reloadHomePulse(latestOverviewCtx);
});
