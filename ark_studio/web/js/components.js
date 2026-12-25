// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, clear, typeColor, fmtDate, fmtDateTime, relativeTime, dueState, typeBadge, statusPill, impDot, tagChip, avatarFor, copyText, linksLabel } from "./dom-core.js"; import { isImeComposing, trackImeComposition } from "./ime-guard.js";
import { t, getLang, typeLabel, statusLabel, impLabel, relLabel, nsLabel } from "./i18n.js";
import { icon } from "./icons.js"; import { mountCreateDispatch, mountQuickTypeBar, quickCreatePlaceholder } from "./quick-dispatch.js"; import { hasActiveAgentOwner } from "./task-handoff-model.js"; import { defaultCreateQuick, simpleModeActive } from "./simple-mode-ui.js";
import { api } from "./api.js";
import { sortNeedsValues } from "./needs-model.js";
import {
  S, baseTypes, selectedTypes, typeChips, selectedStatuses, selectedImportance, activeFilterCount,
  filterDiffFromDefault, hasFilterDefault, emptyFilters, normalizeFilters, toggleTypeFilter,
  toggleStatusFilter, toggleImportanceFilter, RECENT_DAYS,
} from "./state.js";
import { openContextMenu } from "./context-menu.js";
import { attachChipGroupMenu, railChip } from "./filter-chip-menu.js";
import { applyRailGroup } from "./filter-group-model.js";
import { tagTree } from "./tag-tree.js";
import { applyToggle, buildTagTree, subtreePaths, treePaths } from "./tag-tree-model.js";
import { assigneeChip, assigneeFilterSection } from "./assignee.js";
import { isArkSource, rememberInfoHubPath } from "./import-ark-model.js";
import { displayName } from "./users.js";
import { agentTitle, arkSessionOf, sessionIdOf, shortSessionId } from "./agent-names.js";
import { withDesktopGroups, newProjectLocation } from "./desktop-hub.js";
import { liveProjectPicker } from "./project-picker.js";
import { fallbackNotice } from "./project-storage-model.js";
import { keepView, scrollParent } from "./scroll-keep.js";
import { singleFlight } from "./single-flight.js";
import { renderFullModeMarkerFilterGroup, formatSelectedMarkerTag } from "./feed/feed-marker-filter.js";
import { pushNotification, isDrawerOpen, normalizeNotificationKind, defaultToastDuration } from "./notifications-center.js";

const KIND_COLORS = {topic: "#3b82f6", todo: "#ef4444", event: "#a855f7", decision: "#f59e0b",
  question: "#eab308", announcement: "#14b8a6", resource: "#10b981", digest: "#64748b", note: "#94a3b8"};

const OVERLAY = () => document.getElementById("overlay-root");
const TOASTS = () => document.getElementById("toast-root");
const MAX_VISIBLE_TOASTS = 5;

function toastSeverityIcon(kind) {
  if (kind === "ok") return "check";
  if (kind === "warn" || kind === "err") return "alert";
  return "info";
}

function isDesktopToastViewport() {
  if (typeof window === "undefined") return false;
  if (window.matchMedia) return window.matchMedia("(min-width: 761px)").matches;
  return window.innerWidth > 760;
}

// `action` ({ label, onClick }) adds a button (e.g. Undo) that closes the
// toast; `duration` (ms) overrides the per-severity default (err 6.5s, warn 4.8s, others 3.5s).
export function toast(message, kind = "", { action = null, duration } = {}) {
  const text = String(message ?? "");
  if (!text.trim() || text.includes(t("mobile.desktop_only"))) return;
  const normalizedKind = normalizeNotificationKind(kind);
  pushNotification({ message: text, kind: normalizedKind, actionLabel: action?.label || "" });
  const root = TOASTS();
  if (!root || (isDesktopToastViewport() && isDrawerOpen())) return;
  const effectiveDuration = Number.isFinite(duration) && duration > 0 ? duration : defaultToastDuration(normalizedKind);
  const visible = [...root.querySelectorAll(":scope > .toast:not(.toast-download)")];
  while (visible.length >= MAX_VISIBLE_TOASTS) visible.shift()?.remove();
  let remaining = effectiveDuration, startedAt = 0, fadeTimer = 0, removeTimer = 0, copyResetTimer = 0, closed = false;
  const clearTimers = () => { clearTimeout(fadeTimer); clearTimeout(removeTimer); fadeTimer = 0; removeTimer = 0; };
  const cleanup = () => { clearTimers(); clearTimeout(copyResetTimer); copyResetTimer = 0; el.remove(); };
  const dismissNow = () => {
    if (closed) return;
    closed = true;
    clearTimers();
    el.classList.add("leaving");
    setTimeout(cleanup, 180);
  };
  const startTimers = () => {
    if (closed) return;
    clearTimers();
    startedAt = Date.now();
    const ms = Math.max(300, remaining);
    fadeTimer = setTimeout(() => el.classList.add("leaving"), Math.max(120, ms - 260));
    removeTimer = setTimeout(() => { closed = true; cleanup(); }, ms);
  };
  const pauseTimers = () => {
    if (closed || !removeTimer) return;
    remaining = Math.max(900, remaining - (Date.now() - startedAt));
    clearTimers();
    el.classList.remove("leaving");
  };
  const copyBtn = normalizedKind === "err" ? h("button", {
    class: "toast-ctrl-btn toast-copy", type: "button", title: t("notif.copy"), "aria-label": t("notif.copy"),
    onclick: async (event) => {
      event.stopPropagation();
      if (!(await copyText(text))) return;
      const setCopyState = (copied) => {
        const label = t(copied ? "notif.copied" : "notif.copy");
        copyBtn.classList.toggle("copied", copied);
        copyBtn.title = label;
        copyBtn.setAttribute("aria-label", label);
        clear(copyBtn);
        copyBtn.appendChild(icon(copied ? "check" : "copy", "sm"));
      };
      setCopyState(true);
      clearTimeout(copyResetTimer);
      copyResetTimer = setTimeout(() => setCopyState(false), 1500);
    },
  }, icon("copy", "sm")) : null;
  const closeBtn = h("button", {
    class: "toast-ctrl-btn toast-close", type: "button", title: t("notif.dismiss"), "aria-label": t("notif.dismiss"),
    onclick: (event) => { event.stopPropagation(); dismissNow(); },
  }, icon("x", "sm"));
  const el = h("div", {
    class: `toast ${normalizedKind} ${action ? "has-action" : ""}`.trim(),
    role: normalizedKind === "err" ? "alert" : "status",
  },
    h("span", { class: "toast-icon", "aria-hidden": "true" }, icon(toastSeverityIcon(normalizedKind), "sm")),
    h("span", { class: "toast-msg" }, text),
    action ? h("button", {
      class: "toast-action", type: "button", onclick: () => { dismissNow(); action.onClick?.(); },
    }, action.label) : null,
    h("span", { class: "toast-controls" }, copyBtn, closeBtn));
  el.addEventListener("mouseenter", pauseTimers);
  el.addEventListener("mouseleave", startTimers);
  el.addEventListener("focusin", pauseTimers);
  el.addEventListener("focusout", startTimers);
  root.appendChild(el);
  startTimers();
}

export function openModal({ title, body, actions = [], wide = false, onClose = null, dismissable = true, enterConfirm = false, raised = false }) {
  // A modal can sit above an open inspector; only replace other modals.
  const root = OVERLAY();
  // A replaced modal also drops its keyboard handler (otherwise every
  // replaced dialog kept listening for Escape / Enter on the document).
  root?.querySelectorAll(":scope > .modal-backdrop").forEach((el) => { el._disposeModal?.(); el.remove(); });
  const modal = h("div", { class: `modal ${wide ? "wide" : ""}`.trim(), onclick: (e) => e.stopPropagation() });
  const head = h("div", { class: "modal-head" }, h("h3", null, title),
    h("button", { class: "icon-btn", title: t("action.close"), onclick: () => close(true) }, icon("x")));
  const bodyEl = h("div", { class: "modal-body" }, body);
  const foot = h("div", { class: "modal-foot" });
  // raised: above the first-run Welcome and the guide (a prompt the
  // desktop app asked for while the page was starting).
  const backdrop = h("div", { class: raised ? "modal-backdrop raised" : "modal-backdrop", onclick: () => { if (dismissable) close(false); } }, modal);
  modal.append(head, bodyEl);
  if (actions.length) {
    for (const action of actions) {
      if (action.spacer) { foot.appendChild(h("div", { class: "spacer" })); continue; }
      if (action.hint) { foot.appendChild(h("span", { class: "hint" }, action.hint)); continue; }
      // One run at a time (single-flight.js): the button is disabled while
      // its action is pending, so a second click or Enter does not repeat it.
      const btn = h("button", {
        class: `btn ${action.primary ? "primary" : ""} ${action.danger ? "danger" : ""} ${action.ghost ? "ghost" : ""}`.trim(),
        disabled: action.disabled,
        onclick: singleFlight(async (e) => {
          if (action.onClick) {
            btn.disabled = true;
            btn.setAttribute("aria-busy", "true");
            let result;
            try {
              result = await action.onClick(e, close);
            } finally {
              btn.disabled = Boolean(action.disabled);
              btn.removeAttribute("aria-busy");
            }
            if (result === false) return;
          }
          if (action.close !== false) close(true);
        }),
      }, action.label);
      action._btn = btn;
      foot.appendChild(btn);
    }
    modal.appendChild(foot);
  }
  root.appendChild(backdrop); const modalIme = trackImeComposition(modal);
  const key = (e) => {
    if (e.key === "Escape" && dismissable) {
      e.preventDefault();
      e.stopPropagation();
      close(false);
      return;
    }
    if (enterConfirm && e.key === "Enter" && !e.shiftKey && !isImeComposing(e, modalIme)) {
      const target = actions.find((a) => a.primary && a.onClick)
        || actions.find((a) => a.danger && a.onClick);
      if (target) {
        e.preventDefault();
        target._btn?.click();
      }
    }
    if ((e.metaKey || e.ctrlKey) && e.key === "Enter" && !isImeComposing(e, modalIme)) {
      const primary = actions.find((a) => a.primary && a.onClick);
      primary?._btn?.click();
    }
  };
  document.addEventListener("keydown", key);
  // Replacement only detaches the listener; close() still runs onClose later
  // if an action closes this modal after opening the next one.
  backdrop._disposeModal = () => document.removeEventListener("keydown", key);
  let closed = false;
  function close(ok) {
    if (closed) return;
    closed = true;
    document.removeEventListener("keydown", key);
    backdrop.remove();
    // Parked backdrop graphs (graph.js wakeBackdrop) continue.
    window.dispatchEvent(new CustomEvent("ark:modal-close"));
    onClose?.(ok);
  }
  setTimeout(() => {
    const focusable = modal.querySelector("input,textarea,select,button.primary");
    focusable?.focus();
  }, 20);
  return { close, body: bodyEl, modal, backdrop, actions };
}

export function closeOverlay() {
  const root = OVERLAY();
  if (!root) return;
  const active = root.querySelector(".drawer, .modal-backdrop, .palette-backdrop");
  if (active) clear(root);
}

export function confirmDialog(message, { title = t("dialog.confirm_title"), danger = false, confirmLabel = t("action.continue") } = {}) {
  return new Promise((resolve) => {
    openModal({
      title,
      body: h("div", { style: { fontSize: "var(--fs-ui)", color: "var(--sub)", lineHeight: "1.6" } }, message),
      actions: [
        { label: t("action.cancel"), ghost: true, onClick: () => resolve(false) },
        { label: confirmLabel, primary: !danger, danger, onClick: () => resolve(true) },
      ],
      onClose: () => resolve(false),
      enterConfirm: true,
    });
  });
}

// ---------------------------------------------------------------- project UI
// Projects are cards (project-picker.js), shared with the project menu.

// mode: "open" (switch to / open another project: the list and open by
// path), "new" (create a project) or "all" (both, the older combined dialog).
export async function openProjectModal(ctx, mode = "all") {
  const showOpen = mode !== "new", showNew = mode !== "open";
  // Open at once with the known list (as cards); refreshed in the
  // background, cards keep their places.
  const list = showOpen ? liveProjectPicker(ctx, { beforeOpen: () => close() }).el : null;
  const name = h("input", { class: "input", placeholder: t("project.name_placeholder"), id: "new-project-name" });
  const desc = h("textarea", { class: "textarea", style: { minHeight: "58px" }, placeholder: t("project.desc_placeholder") });
  const template = h("select", { class: "select" },
    h("option", { value: "blank" }, t("common.blank")),
    h("option", { value: "paper" }, t("common.paper")),
    h("option", { value: "demo" }, `${t("common.demo")} · PredActor`)); // i18n-ignore: demo project name
  const openPath = h("input", { class: "input", placeholder: "…/MyResearch.ark" }); // i18n-ignore: example path
  // ARK Studio desktop app: local and server groups, and where to create.
  const where = newProjectLocation();
  const openSection = showOpen ? [
    h("div", { class: "section-head", style: { marginTop: 0 } }, h("h2", null, t("project.recent"))),
    withDesktopGroups(list, { close: () => close(), toast: ctx.toast, modal: openModal }),
  ] : [];
  const newSection = showNew ? [
    showOpen ? h("div", { class: "divider" }) : null,
    h("div", { class: "field" }, h("label", null, t("project.new")),
      h("div", { class: "stack", style: { gap: "7px" } }, name, desc, template)),
    where?.el || null,
  ] : [];
  const body = h("div", null, ...openSection, ...newSection,
    !showOpen ? null : h("div", { class: "field" }, h("label", null, t("project.open_path")),
      h("div", { class: "row", style: { flexWrap: "nowrap" } }, openPath,
        h("button", {
          class: "btn", onclick: async () => {
            try {
              const data = await api.openProject({ path: openPath.value.trim() });
              ctx.applyBootstrap(data);
              close();
            } catch (err) { ctx.toast(err.message, "err"); }
          },
        }, t("action.open"))),
      h("div", { class: "muted", style: { fontSize: "var(--fs-2xs)", marginTop: "4px" } }, t("project.path_hint"))));
  const modal = openModal({
    title: mode === "new" ? t("project.new") : mode === "open" ? t("project.open_other") : t("project.title"),
    body,
    wide: showOpen,
    actions: !showNew ? [{ label: t("action.close"), ghost: true }] : [
      { label: t("action.cancel"), ghost: true },
      {
        label: t("project.create"), primary: true,
        onClick: async () => {
          // On a server: created there by the app when it is linked, else
          // the server's own new-project dialog opens in this window.
          if (where && where.value() !== "local") {
            const done = await where.createOnServer({ name: name.value, description: desc.value.trim(),
              template: template.value, toast: ctx.toast, close });
            return done ? undefined : false;
          }
          const title = name.value.trim();
          if (!title) { ctx.toast(t("error.required"), "err"); return false; }
          try {
            const data = await api.createProject({ name: title, description: desc.value.trim(), template: template.value });
            ctx.applyBootstrap(data);
            const notice = fallbackNotice(data);
            ctx.toast(notice ? t(...notice) : t("project.toast.created", { name: title }), notice ? "err" : "ok", notice ? { duration: 8000 } : undefined);
            close();
          } catch (err) { ctx.toast(err.message, "err"); return false; }
        },
      },
    ],
  });
  // Room for about three project cards per row.
  if (showOpen) modal.modal.classList.add("project-open-dialog");
  function close() { modal.close(); }
}

// The types a beginner works with come first in the New dialog; the rest sit
// under "More types".
const COMMON_TYPES = ["idea", "question", "claim", "evidence", "task", "note"];

const CREATE_SESSION_TYPES = new Set(["idea", "question", "task"]);

export function canStartSessionFromCreate({ type, project, readOnly, hasLauncher } = {}) {
  return CREATE_SESSION_TYPES.has(type) && !project?.demo && project?.id !== "ark-demo" && !readOnly && Boolean(hasLauncher);
}

export function ideaSessionPrefill(unit, { title = "", body = "" } = {}) {
  const cleanTitle = String(unit?.title || title || "").trim();
  const cleanBody = String(body || "").trim();
  return {
    task: unit?.uid || "",
    title: cleanTitle,
    prompt: cleanBody ? `${cleanTitle}\n\n${cleanBody}` : cleanTitle,
  };
}

// "New claim" / "新建论断": buttons and dialog titles name what they create.
export function newTypeLabel(type) {
  const label = typeLabel(type);
  return t("create.new_type", { type: getLang() === "en" ? label.toLowerCase() : label });
}

export function openCreateUnit(ctx, defaults = {}) {
  const vocab = ctx.S.vocab;
  const type = defaults.type || defaultTypeForTab(ctx.S.tab, ctx.S.sub);
  // Capture idea is a one-line form (Enter creates); "More fields" opens the rest.
  const quick = defaultCreateQuick(defaults, simpleModeActive(ctx));
  const title = h("input", { class: "input", placeholder: quick ? quickCreatePlaceholder(type) : t("common.title"), id: "create-title" });
  const typeIds = (vocab?.types || []).map((item) => item.id);
  const option = (id) => h("option", { value: id, selected: id === type ? true : undefined }, typeLabel(id));
  const common = COMMON_TYPES.filter((id) => typeIds.includes(id));
  const rest = typeIds.filter((id) => !common.includes(id));
  const typeSel = h("select", { class: "select" },
    common.length && rest.length
      ? [h("optgroup", { label: t("create.common_types") }, common.map(option)),
        h("optgroup", { label: t("create.more_types") }, rest.map(option))]
      : typeIds.map(option));
  typeSel.value = type;
  const statusSel = h("select", { class: "select" },
    (vocab?.statuses || []).map((item) => h("option", { value: item.id, selected: item.id === (defaults.status || "open") ? true : undefined }, statusLabel(item.id))));
  const impSel = h("select", { class: "select" },
    (vocab?.importance || []).map((item) => h("option", { value: item.id, selected: item.id === (defaults.importance || "p2") ? true : undefined }, impLabel(item.id))));
  const body = h("textarea", { class: "textarea", style: { minHeight: quick ? "64px" : "110px" }, placeholder: quick ? t("create.quick_body") : `${t("inspector.body")}…` });
  const tags = h("input", { class: "input", placeholder: "topic:control, stage:capture" }); // i18n-ignore: example tag values
  const start = h("input", { class: "input", type: "date", value: defaults.start_at || "" });
  const end = h("input", { class: "input", type: "date", value: defaults.end_at || "" });
  const typeRow = h("div", { class: "field-row three", hidden: quick },
    h("div", { class: "field" }, h("label", null, t("common.type")), typeSel),
    h("div", { class: "field" }, h("label", null, t("common.status")), statusSel),
    h("div", { class: "field" }, h("label", null, t("common.importance")), impSel));
  const extra = h("div", { hidden: quick },
    h("div", { class: "field" }, h("label", null, t("common.tags")), tags),
    h("div", { class: "field-row" },
      h("div", { class: "field" }, h("label", null, t("common.start")), start),
      h("div", { class: "field" }, h("label", null, t("common.end")), end)));
  const more = quick ? h("button", {
    class: "btn sm ghost", type: "button", "data-create-more": "1",
    onclick: () => { typeRow.hidden = false; extra.hidden = false; more.remove(); title.focus(); },
  }, icon("chevron", "sm"), t("create.more_fields")) : null;
  const qd = mountCreateDispatch({ ctx, typeSel, tagsInput: tags, titleInput: title, bodyInput: body });
  const quickTypeBar = quick ? mountQuickTypeBar({ typeSel, initialType: type }) : null;
  const form = h("div", { "data-create-quick": quick ? "1" : undefined },
    quickTypeBar?.el, h("div", { class: "field" }, h("label", null, t("inspector.title")), title),
    typeRow,
    h("div", { class: "field" }, h("label", null, quick ? t("create.quick_body_label") : t("inspector.body")), body),
    extra, more, qd.el);
  const canStartFor = (currentType) => canStartSessionFromCreate({
    type: currentType, project: ctx.S?.project, readOnly: ctx.readOnly,
    hasLauncher: typeof ctx.openSessionLaunch === "function",
  });
  let submitting = false;
  const submitCreate = async ({ startSession = false } = {}) => {
    if (submitting) return false;
    const text = title.value.trim();
    if (!text) { ctx.toast(t("error.required"), "err"); return false; }
    const tagList = tags.value.split(",").map((x) => x.trim()).filter(Boolean);
    const payload = {
      title: text, type: typeSel.value, status: statusSel.value, importance: impSel.value,
      body: body.value, tags: tagList, start_at: start.value || null, end_at: end.value || null,
    };
    submitting = true;
    try {
      if (startSession) {
        await qd.dispatch({
          createPayload: payload, onCreated: () => modal.close(),
          fallbackLaunch: (u) => ctx.openSessionLaunch?.(ideaSessionPrefill(u, { title: text, body: body.value.trim() })),
        });
      } else {
        const data = await api.createUnit(payload);
        modal.close(); ctx.toast(t("toast.created", { uid: data.unit.uid }), "ok");
        await ctx.refresh(); ctx.openUnit(data.unit.uid);
      }
    } catch (err) { ctx.toast(err.message, "err"); return false; } finally { submitting = false; }
  };
  const initialCanStart = canStartFor(type);
  const createAction = { label: t("action.create"), primary: !initialCanStart, onClick: () => submitCreate({ startSession: false }) };
  const startAction = {
    label: [icon("play", "sm"), t("create.create_and_start_session")], primary: initialCanStart,
    onClick: () => submitCreate({ startSession: true }),
  };
  const modal = openModal({
    title: newTypeLabel(type), body: form, wide: false, onClose: () => qd.destroy(),
    actions: [{ label: t("action.cancel"), ghost: true }, createAction, startAction],
  });
  const syncStartButton = () => {
    const canStart = canStartFor(typeSel.value);
    startAction.primary = canStart; createAction.primary = !canStart;
    if (startAction._btn) { startAction._btn.hidden = !canStart; startAction._btn.classList.toggle("primary", canStart); }
    createAction._btn?.classList.toggle("primary", !canStart);
    qd.sync(canStart, startAction._btn);
  };
  startAction._btn?.setAttribute("data-create-start-session", "1");
  syncStartButton();
  const heading = modal.modal.querySelector(".modal-head h3");
  typeSel.addEventListener("change", () => {
    if (heading) heading.textContent = newTypeLabel(typeSel.value);
    if (quick) title.placeholder = quickCreatePlaceholder(typeSel.value);
    quickTypeBar?.sync(typeSel.value); syncStartButton();
  });
  const titleIme = trackImeComposition(title); // Enter creates; Ctrl/Cmd+Enter creates & starts session (IME guarded).
  const bodyIme = trackImeComposition(body);
  title.addEventListener("keydown", (event) => {
    if (event.key !== "Enter" || isImeComposing(event, titleIme)) return;
    event.preventDefault();
    event.stopPropagation();
    ((event.ctrlKey || event.metaKey) && canStartFor(typeSel.value) ? startAction : createAction)._btn?.click();
  });
  body.addEventListener("keydown", (event) => {
    if (!(event.ctrlKey || event.metaKey) || event.key !== "Enter" || isImeComposing(event, bodyIme)) return;
    event.preventDefault();
    event.stopPropagation();
    (canStartFor(typeSel.value) ? startAction : createAction)._btn?.click();
  });
  setTimeout(() => title.focus(), 40);
}

function defaultTypeForTab(tab, sub) {
  if (tab === "ideas") return "idea";
  if (tab === "tasks") return "task";
  if (tab === "production") return "production";
  if (tab === "distribution") return "outreach";
  if (tab === "plan") return { story: "story", related: "related_work", method: "method", experiment: "experiment", topic: "topic" }[sub] || "story";
  return "note";
}

export async function openLinkModal(ctx, sourceUnit, targetUnit = null) {
  let target = targetUnit;
  const results = h("div", { class: "link-results hidden" });
  const search = h("input", { class: "input", placeholder: t("inspector.select_target"), value: target ? `${target.uid} · ${target.title}` : "" });
  const relationSel = h("select", { class: "select" },
    (ctx.S.vocab?.relations || []).map((rel) => h("option", { value: rel.id }, relLabel(rel.id))));
  const chosen = h("div", { class: "muted", style: { fontSize: "var(--fs-xs)", minHeight: "16px" } }, target ? `${target.uid} · ${target.title}` : t("inspector.connect_hint"));
  const doSearch = async () => {
    const q = search.value.trim();
    if (target && q === `${target.uid} · ${target.title}`) return;
    target = null;
    chosen.textContent = t("action.loading");
    try {
      const data = await api.units({ q, limit: 8, facets: 0 });
      clear(results);
      for (const unit of data.items) {
        results.appendChild(h("button", {
          type: "button",
          onclick: () => {
            target = unit;
            search.value = `${unit.uid} · ${unit.title}`;
            chosen.textContent = `${unit.uid} · ${unit.title}`;
            results.classList.add("hidden");
          },
        }, h("span", { class: "u" }, unit.uid), unit.title));
      }
      results.classList.toggle("hidden", !data.items.length);
      chosen.textContent = data.items.length ? t("inspector.select_target") : t("common.no_results");
    } catch (err) { chosen.textContent = err.message; }
  };
  let timer = null;
  search.addEventListener("input", () => { clearTimeout(timer); timer = setTimeout(doSearch, 220); });
  const body = h("div", null,
    h("div", { class: "field" }, h("label", null, t("inspector.select_target")),
      h("div", { class: "link-search" }, search, results)),
    h("div", { class: "field-row" },
      h("div", { class: "field" }, h("label", null, t("inspector.relation")), relationSel),
      h("div", { class: "field" }, h("label", null, t("common.source")), h("div", { class: "input", style: { opacity: ".8" } }, `${sourceUnit.uid} · ${sourceUnit.title}`))),
    h("div", { class: "muted", style: { fontSize: "var(--fs-xs)" } }, t("inspector.connect_hint")));
  const modal = openModal({
    title: `${t("inspector.add_connection")} · ${sourceUnit.uid}`,
    body,
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: t("action.connect"), primary: true,
        onClick: async () => {
          if (!target) { ctx.toast(t("inspector.select_target"), "err"); return false; }
          try {
            await api.createLink({ source: sourceUnit.id, target: target.id, relation: relationSel.value });
            modal.close();
            ctx.toast(t("toast.linked"), "ok");
            // A graph keeps camera and positions (only the new link appears).
            await (ctx.refreshData ? ctx.refreshData() : ctx.refresh());
            if (ctx.S.drawerOpen && ctx.S.detail?.id) await ctx.reloadDetail();
          } catch (err) { ctx.toast(err.message, "err"); return false; }
        },
      },
    ],
  });
  setTimeout(() => search.focus(), 40);
}

export async function openRelationModal(ctx, edge, source, target) {
  const relationSel = h("select", { class: "select" },
    (ctx.S.vocab?.relations || []).map((rel) =>
      h("option", { value: rel.id, selected: rel.id === edge.relation ? true : undefined }, relLabel(rel.id))));
  relationSel.value = edge.relation || "unset";
  const body = h("div", null,
    h("div", { class: "notice" }, icon("link", "sm"), h("div", null, t("edge.change_hint"))),
    h("div", { class: "link-trace" },
      h("span", null, `${source?.uid || "?"} · ${source?.title || ""}`),
      icon("arrowRight", "sm"),
      h("span", null, `${target?.uid || "?"} · ${target?.title || ""}`)),
    h("div", { class: "field" }, h("label", null, t("edge.relation")), relationSel));
  const modal = openModal({
    title: t("edge.relation"),
    body,
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: t("action.save"), primary: true,
        onClick: async () => {
          try {
            await api.updateLink(edge.id, { relation: relationSel.value });
            modal.close();
            ctx.toast(t("edge.saved"), "ok");
            // Update the local edge only: a full route refresh would throw
            // away graph camera/selection just for a relation label change.
            ctx.updateEdgeRelation?.(edge, relationSel.value);
          } catch (err) { ctx.toast(err.message, "err"); return false; }
        },
      },
    ],
  });
}

// "Run with agent" (dispatch) is offered only on tasks that still wait for
// work: Inbox, Open and Blocked without a live owning agent (not active, in review or done).
const RUNNABLE_STATUSES = new Set(["inbox", "open", "blocked"]);
export function canRunWithAgent(unit) {
  return unit?.type === "task" && RUNNABLE_STATUSES.has(unit.status || "open") && !hasActiveAgentOwner(unit);
}

export async function openDispatchModal(ctx, unit) {
  let data;
  try { data = await api.dispatch(unit.uid || unit.id); } catch (err) { ctx.toast(err.message, "err"); return; }
  const prompt = h("pre", { class: "prompt-box" }, data.prompt);
  const trace = h("div", { class: "stack", style: { gap: "5px", marginBottom: "10px" } },
    traceRow(t("plan.experiment.title"), data.experiment),
    traceRow(t("type.claim"), data.claim),
    traceRow(t("type.agent"), data.agent),
    traceRow(t("type.host"), data.host));
  const body = h("div", null,
    h("div", { class: "notice" }, icon("info"), h("div", null, t("tasks.dispatch_hint"))),
    trace, prompt);
  const modal = openModal({
    title: `${t("tasks.dispatch")} · ${unit.uid}`,
    body,
    wide: true,
    actions: [
      { label: t("action.close"), ghost: true },
      {
        label: t("tasks.copy_prompt"),
        onClick: async () => { await copyText(data.prompt); ctx.toast(t("toast.copied"), "ok"); },
      },
      {
        label: unit.status === "active" ? t("action.close") : t("tasks.mark_active"), primary: unit.status !== "active",
        onClick: async () => {
          if (unit.status === "active") return;
          try {
            await api.updateUnit(unit.uid, { status: "active" });
            ctx.toast(t("toast.status", { status: statusLabel("active") }), "ok");
            modal.close();
            await ctx.refresh();
          } catch (err) { ctx.toast(err.message, "err"); return false; }
        },
      },
    ],
  });
}

function traceRow(label, value) {
  return h("div", { class: "row", style: { fontSize: "var(--fs-xs)", alignItems: "baseline" } },
    h("span", { style: { width: "104px", color: "var(--mute)", flex: "0 0 auto" } }, label),
    value ? h("span", null, `${value.uid} · ${value.title}`) : h("span", { style: { color: "var(--red)" } }, t("common.none")));
}

// ------------------------------------------------------------------ import UI
export async function openImportModal(ctx) {
  const body = h("div", { class: "loading" }, h("span", { class: "spinner" }), t("action.loading"));
  const modal = openModal({
    title: t("import.title"), body, wide: true,
    actions: [{ label: t("action.close"), ghost: true }],
  });
  let sources = [];
  try {
    sources = (await api.importSources()).sources || [];
  } catch (err) { ctx.toast(err.message, "err"); }
  let preview = null;
  const pathInput = h("input", {
    class: "input",
    value: ctx.S.infoHubPath || sources[0]?.path || "",
    placeholder: "…/info-hub/data/hub.db", // i18n-ignore: example path
  });
  const previewBox = h("div", null);
  const mode = h("select", { class: "select" },
    h("option", { value: "topics" }, t("import.topics")),
    h("option", { value: "all" }, t("import.all")));
  const update = h("input", { type: "checkbox" });
  const loadPreview = async () => {
    const path = pathInput.value.trim();
    if (!path) { ctx.toast(t("import.no_source"), "err"); return; }
    clear(previewBox);
    previewBox.appendChild(h("div", { class: "loading" }, h("span", { class: "spinner" }), t("action.loading")));
    try {
      preview = await api.previewImport(path);
      clear(previewBox);
      previewBox.append(...[
        h("div", { class: "row", style: { gap: "12px", marginBottom: "8px" } },
          h("span", { class: "pill" }, t("import.found", { n: preview.units })),
          h("span", { class: "pill ok" }, t("import.topics_found", { n: preview.topics })),
          h("span", { class: "pill" }, t("import.links_found", { n: preview.links })),
          h("span", { class: "muted", style: { fontSize: "var(--fs-2xs)" } }, preview.path)),
        preview.sample?.length ? h("div", { class: "stack", style: { gap: "3px" } },
          h("div", { class: "rail-label", style: { marginTop: "6px" } }, t("import.sample")),
          ...preview.sample.map((item) => h("div", { class: "row", style: { fontSize: "var(--fs-xs)", alignItems: "baseline" } },
            h("span", { class: "pill" }, item.kind || "?"),
            h("span", { style: { overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" } }, item.title)))) : null,
        h("div", { class: "muted", style: { fontSize: "var(--fs-2xs)", marginTop: "8px" } }, t("import.tags_preserved")),
      ].filter(Boolean));
    } catch (err) {
      clear(previewBox);
      previewBox.appendChild(h("div", { class: "notice" }, icon("alert"), h("div", null, err.message)));
    }
  };
  const form = h("div", null,
    h("div", { class: "notice" }, icon("info"), h("div", null, t("import.subtitle"))),
    h("div", { class: "field" }, h("label", null, t("import.source")),
      h("div", { class: "row", style: { flexWrap: "nowrap" } }, pathInput,
        h("button", { class: "btn", onclick: loadPreview }, t("import.preview")))),
    h("div", { class: "field-row" },
      h("div", { class: "field" }, h("label", null, t("import.mode")), mode),
      h("div", { class: "field" }, h("label", null, t("import.options")),
        h("label", { class: "row", style: { height: "32px", gap: "6px", fontSize: "var(--fs-xs)", color: "var(--sub)", textTransform: "none", letterSpacing: "0", fontWeight: "400" } }, update, t("import.update")))),
    previewBox);
  clear(body);
  body.appendChild(form);
  if (sources.length) {
    loadPreview();
  } else {
    previewBox.appendChild(h("div", { class: "muted", style: { fontSize: "var(--fs-xs)" } }, t("import.no_source")));
  }
  // Replace footer with the import action now that the body exists.
  modal.modal.querySelector(".modal-foot")?.append(
    h("button", {
      class: "btn primary",
      onclick: async () => {
        if (!preview) { ctx.toast(t("import.preview"), "err"); return; }
        try {
          const result = await api.importInfoHub({ path: pathInput.value.trim(), mode: mode.value, update: update.checked });
          ctx.toast(t("import.done", result), "ok");
          modal.close();
          await ctx.refresh();
        } catch (err) { ctx.toast(err.message, "err"); }
      },
    }, t("import.import")));
}

// ------------------------------------------------------------------ extract UI
export function openExtractModal(ctx) {
  const text = h("textarea", {
    class: "textarea", style: { minHeight: "180px" }, placeholder: t("ideas.extract_placeholder"),
  });
  const body = h("div", null,
    h("div", { class: "notice" }, icon("info", "sm"), h("div", null, t("ideas.extract_hint"))),
    h("div", { class: "field" }, h("label", null, t("ideas.extract_title")), text));
  const modal = openModal({
    title: t("ideas.extract"),
    body,
    wide: true,
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: t("ideas.extract_button"), primary: true,
        onClick: async () => {
          if (!text.value.trim()) { ctx.toast(t("error.required"), "err"); return false; }
          try {
            const data = await api.extract({ text: text.value });
            ctx.toast(t("ideas.extracted", { n: data.created_count }), "ok");
            modal.close();
            await ctx.refresh();
            if (data.created?.[0]) ctx.openUnit(data.created[0].uid);
          } catch (err) { ctx.toast(err.message, "err"); return false; }
        },
      },
    ],
  });
  setTimeout(() => text.focus(), 40);
}

// ------------------------------------------------------------------ graph checks
// The "Graph checks" drawer (deterministic local checks, no model); the chat
// is the Assistant.  ctx.openAssistant keeps its name for older callers.
export async function openAssistant(ctx) {
  closeOverlay();
  const root = OVERLAY();
  const body = h("div", { class: "drawer-body" });
  const head = h("div", { class: "drawer-head" },
    h("span", { style: { width: "26px", height: "26px", borderRadius: "7px", display: "grid", placeItems: "center", background: "var(--accent-soft)", color: "var(--accent-2)" } }, icon("check", "sm")),
    h("div", null, h("div", { style: { fontSize: "var(--fs-ui)", fontWeight: "700" } }, t("assistant.title")),
      h("div", { style: { fontSize: "var(--fs-2xs)", color: "var(--mute)" } }, t("assistant.local"))),
    h("div", { class: "spacer" }),
    h("button", { class: "icon-btn", title: t("action.close"), onclick: () => closeAssistant() }, icon("x")));
  const tabs = h("div", { class: "tabs-inline", style: { padding: "0 14px 9px" } });
  const drawer = h("div", { class: "drawer" }, head, tabs, body);
  const backdrop = h("div", { class: "drawer-backdrop", onclick: () => closeAssistant() });
  root.append(backdrop, drawer);
  function closeAssistant() { drawer.remove(); backdrop.remove(); }
  const show = async (which = "insights") => {
    clear(tabs);
    tabs.append(
      h("button", { class: which === "insights" ? "on" : "", onclick: () => show("insights") }, t("assistant.insights")),
      h("button", { class: which === "api" ? "on" : "", onclick: () => show("api") }, t("assistant.api")));
    clear(body);
    if (which === "insights") {
      body.appendChild(h("div", { class: "loading" }, h("span", { class: "spinner" }), t("action.loading")));
      try {
        const data = await api.insights();
        clear(body);
        body.append(
          h("div", { style: { fontSize: "var(--fs-sm)", color: "var(--sub)", marginBottom: "10px", lineHeight: "1.55" } }, t("assistant.subtitle")),
          h("div", { class: "row", style: { marginBottom: "10px" } },
            h("button", { class: "btn sm ghost", onclick: () => show("insights") }, icon("refresh", "sm"), t("assistant.refresh"))));
        if (!data.insights.length) {
          body.appendChild(h("div", { class: "empty sm" }, t("assistant.no_insights")));
        } else {
          const list = h("div", { class: "stack", style: { gap: "7px" } });
          for (const insight of data.insights) {
            list.appendChild(h("div", { class: "panel", style: { padding: "9px 10px" } },
              h("div", { class: "row", style: { gap: "6px", marginBottom: "4px" } },
                h("span", { class: `pill ${insight.severity === "high" ? "bad" : insight.severity === "medium" ? "warn" : ""}`.trim() }, t(`assistant.severity.${insight.severity}`)),
                h("span", { class: "muted", style: { fontSize: "var(--fs-2xs)", textTransform: "uppercase", letterSpacing: ".05em" } },
                  t(`assistant.kind.${insight.kind}`) === `assistant.kind.${insight.kind}` ? insight.kind.replaceAll("-", " ") : t(`assistant.kind.${insight.kind}`))),
              h("div", { style: { fontSize: "var(--fs-sm)", fontWeight: "600", lineHeight: "1.45" } }, insight.title),
              h("div", { style: { fontSize: "var(--fs-xs)", color: "var(--mute)", marginTop: "3px", lineHeight: "1.5" } },
                t(`assistant.detail.${insight.kind}`) === `assistant.detail.${insight.kind}`
                  ? insight.detail
                  : t(`assistant.detail.${insight.kind}`)),
              h("div", { class: "row", style: { marginTop: "7px" } },
                insight.ops?.length ? h("button", {
                  class: "btn sm", onclick: async () => {
                    try { await api.applyInsight(insight); ctx.toast(t("toast.applied"), "ok"); await ctx.refresh(); show("insights"); }
                    catch (err) { ctx.toast(err.message, "err"); }
                  },
                }, t("assistant.apply")) : null,
                insight.unit_ids?.[0] ? h("button", {
                  class: "btn sm ghost", onclick: () => { closeAssistant(); ctx.openUnit(insight.unit_ids[0]); },
                }, t("assistant.open")) : null)));
          }
          body.appendChild(list);
        }
      } catch (err) {
        clear(body);
        body.appendChild(h("div", { class: "notice" }, icon("alert"), h("div", null, err.message)));
      }
    } else {
      // Agents authenticate with a personal token (Settings › Personal › Access tokens).
      const endpoints = [
        "GET  /api/agent/v1/context",
        "GET  /api/agent/v1/units?type=task&status=active",
        "POST /api/agent/v1/units",
        "PATCH /api/agent/v1/units/{id}",
        "POST /api/agent/v1/links",
      ].join("\n");
      const openTokens = () => {
        closeAssistant();
        if (ctx.openSettingsAt) { ctx.openSettingsAt("agentAccess"); return; }
        try { localStorage.setItem("ark.settingsTab", "agentAccess"); } catch { /* storage unavailable */ }
        ctx.navigate?.("settings");
      };
      body.append(
        h("div", { style: { fontSize: "var(--fs-sm)", color: "var(--sub)", lineHeight: "1.55", marginBottom: "12px" } }, t("assistant.api_hint")),
        h("div", { class: "row", style: { marginBottom: "12px" } },
          h("button", { class: "btn sm", onclick: openTokens }, icon("key", "sm"), t("assistant.open_tokens"))),
        h("div", { class: "field" }, h("label", null, t("assistant.endpoints")),
          h("pre", { class: "code-box" }, endpoints)));
    }
  };
  show("insights");
}

// -------------------------------------------------------------------- rail
// embedded: the rail of another project's units (Ideas › Import from an ARK
// project, import-ark.js): appended to host, without the tab's defaults.
//
// Every rebuild keeps the scroll offset, the focused control and the
// open/closed tag groups (scroll-keep.js), so a chip click never jumps.
export function renderFilterRail(host, ctx, options = {}) {
  if (options.embedded) return buildFilterRail(host, ctx, options);
  return keepView(host, () => buildFilterRail(host, ctx, options));
}

// ARK's own filter rail, bound to the source's filters (S.importFilters).
// Lives alongside renderFilterRail (re-exported by import-ark.js) to avoid a
// components.js <-> import-ark.js cycle.
export function renderArkImportRail(host, ctx) {
  const stateSrc = ctx.S;
  stateSrc.importFilters = normalizeFilters(stateSrc.importFilters || emptyFilters());
  const state = {
    filters: stateSrc.importFilters, facets: stateSrc.importFacets || {}, tab: "map", sub: null, filterTab: "ark",
    vocab: stateSrc.vocab, session: stateSrc.session, project: { id: stateSrc.importSource }, units: [], railOpen: stateSrc.railOpen,
  };
  const changed = () => { stateSrc.importFilters = state.filters; ctx.updateArkImportGraph?.(); };
  const proxy = {
    S: state,
    setFilter: (key, value) => { state.filters[key] = value; changed(); },
    setTimeMode: (mode) => { state.filters.timeMode = ["all", "timeline", "recent", "overdue"].includes(mode) ? mode : "all"; changed(); },
    setRecentDays: (days) => {
      state.filters.recentDays = RECENT_DAYS.includes(Number(days)) ? Number(days) : 7;
      state.filters.timeMode = "recent";
      changed();
    },
    setTimeRange: (from, to) => { state.filters.timeMode = "timeline"; state.filters.from = from || ""; state.filters.to = to || ""; changed(); },
    toggleFilterValue: (key, value) => {
      // Every type: the rail shows the Map scope, not this tab's.
      if (key === "types") toggleTypeFilter(state.filters, value, baseTypes("map"));
      else {
        const list = state.filters[key] || [];
        state.filters[key] = list.includes(value) ? list.filter((x) => x !== value) : [...list, value];
      }
      changed();
    },
    toggleAllTypes: (selected) => { state.filters.types = []; state.filters.typesNone = !selected; changed(); },
    toggleStatus: (status, base) => { toggleStatusFilter(state.filters, status, base); changed(); },
    toggleAllStatuses: (selected) => { state.filters.statuses = []; state.filters.statusesNone = !selected; changed(); },
    toggleImportance: (value, base) => { toggleImportanceFilter(state.filters, value, base); changed(); },
    toggleAllImportance: (selected) => { state.filters.importanceLevels = []; state.filters.importanceNone = !selected; changed(); },
    clearFilters: () => { state.filters = emptyFilters(); changed(); },
    applyFilterGroup: (group, action, base, value) => { applyRailGroup(state.filters, group, action, base, value); changed(); },
    closeFilters: () => ctx.closeFilters?.(),
  };
  renderFilterRail(host, proxy, { embedded: true });
}

// Tag groups the user opened or closed by hand, by namespace.  Without this a
// rebuild re-applied the default (groups over 10 values collapsed).
const railGroupOpen = new Map();

function buildFilterRail(host, ctx, { embedded = false } = {}) {
  const { S: state } = ctx;
  const facets = state.facets || { types: {}, statuses: {}, importance: {}, namespaces: {} };
  const base = baseTypes(state.tab, state.sub);
  if (!embedded) clear(host);
  if (state.tab === "ideas" && !embedded) {
    host.appendChild(railTabs(state, ctx));
    if (state.filterTab === "infohub") {
      if (isArkSource(state.importSource)) renderArkImportRail(host, ctx);
      else renderInfoHubRail(host, ctx);
      return;
    }
  }
  const diff = embedded ? [] : filterDiffFromDefault(state.filters);
  const savedDefault = !embedded && hasFilterDefault();
  const head = h("div", { class: "rail-head" },
    h("div", { class: "rail-title" }, t("action.filters"),
      diff.length ? h("span", {
        class: "rail-diff-dot", role: "status",
        title: t(savedDefault ? "filters.differs_saved" : "filters.differs_builtin", { n: diff.length }),
        "aria-label": t(savedDefault ? "filters.differs_saved" : "filters.differs_builtin", { n: diff.length }),
      }) : null),
    h("div", { class: "row tight" },
      activeFilterCount(state.filters) ? h("span", { class: "pill" }, t("filters.active", { n: activeFilterCount(state.filters) })) : null,
      activeFilterCount(state.filters) ? h("button", { class: "rail-clear-btn", type: "button", title: t("filters.clear"), onclick: () => ctx.clearFilters() }, t("filters.clear")) : null,
      h("button", { class: "icon-btn", title: t("action.close"), style: { display: window.innerWidth <= 980 ? "grid" : "none" }, onclick: () => { state.railOpen = false; host.classList.remove("open"); ctx.closeFilters?.(); } }, icon("x"))));
  host.appendChild(head);
  if (!embedded) {
  host.appendChild(h("div", { class: "rail-defaults" },
    h("button", {
      class: "rail-default-btn rail-reset", type: "button", disabled: !diff.length,
      title: t(savedDefault ? "filters.reset_saved_hint" : "filters.reset_builtin_hint"), onclick: () => ctx.resetFilters(),
    }, icon("refresh", "sm"), t("filters.reset")),
    h("button", {
      class: "rail-default-btn rail-set-default", type: "button", disabled: savedDefault && !diff.length,
      title: t("filters.set_default_hint"), onclick: () => ctx.saveFiltersAsDefault(),
    }, icon("pin", "sm"), t("filters.set_default")),
    savedDefault ? h("span", { class: "rail-default-tag", title: t("filters.saved_default_hint") }, t("filters.saved_default")) : null,
    h("button", {
      class: "icon-btn rail-default-more", type: "button", title: t("filters.more"), "aria-label": t("filters.more"), "aria-haspopup": "menu",
      onclick: (event) => {
        const rect = event.currentTarget.getBoundingClientRect();
        openContextMenu({
          x: rect.left, y: rect.bottom + 4, items: [
            { label: t("filters.restore_builtin"), icon: "refresh", disabled: !savedDefault, onClick: () => ctx.clearFiltersDefault() },
            { label: t("filters.clear"), icon: "x", disabled: !activeFilterCount(state.filters), onClick: () => ctx.clearFilters() },
            { separator: true },
            { label: t("topic.save_filters"), icon: "layers", onClick: () => ctx.saveFiltersAsTopic?.() },
          ],
        });
      },
    }, icon("more", "sm"))));
  }

  const search = h("input", {
    class: "filter-input", value: state.filters.q || "", placeholder: t("filters.keyword"),
    onkeydown: (e) => {
      if (e.key === "Enter") { ctx.setFilter("q", e.target.value.trim()); }
    },
  });
  host.appendChild(h("div", { class: "rail-section" }, search));

  // Types
  // Only count types that are in this view's type scope.  A facet may also
  // contain off-scope types (for example Agent in Execute); showing those
  // makes the group total disagree with the visible unit total.
  const typeBase = [...base];
  if (typeBase.length) {
    const selected = selectedTypes(state.filters, typeBase);
    const allSelected = typeBase.every((type) => selected.includes(type));
    const allToggle = h("input", {
      type: "checkbox", checked: allSelected,
      "aria-label": t("map.all_types"),
      onchange: (event) => ctx.toggleAllTypes(event.target.checked),
    });
    allToggle.indeterminate = selected.length > 0 && !allSelected;
    const typeWrap = h("div", { class: "type-filter" });
    for (const type of typeChips(typeBase, facets.types, selected)) {
      const on = selected.includes(type);
      typeWrap.appendChild(railChip(ctx, h("button", {
        class: `type-chip ${on ? "on" : ""}`.trim(),
        "aria-pressed": String(on), dataset: { filterGroup: "types", value: type },
        onclick: () => ctx.toggleFilterValue("types", type),
      }, h("i", { style: { "--dot": typeColor(type) } }), typeLabel(type),
        h("span", { class: "n" }, facets.types?.[type] ?? 0)), "types", typeBase, type));
    }
    host.appendChild(section([
      h("span", null, t("filters.types")),
      h("label", { class: "type-all-toggle", title: t("map.all_types") }, allToggle, t("filters.all")),
    ], typeWrap));
  }

  // Status & importance: same chip/OR behavior as types, without colour dots (only types are colour-coded).  Each field has its
  // own group; status and importance groups combine with AND in the backend.
  const statusBase = [...new Set([
    ...(ctx.S.vocab?.statuses || []).map((item) => item.id),
    ...Object.keys(facets.statuses || {}),
  ])];
  if (statusBase.length) {
    const selected = selectedStatuses(state.filters, statusBase);
    const allSelected = statusBase.every((value) => selected.includes(value));
    const allToggle = h("input", {
      type: "checkbox", checked: allSelected,
      "aria-label": `${t("filters.all")} ${t("filters.status")}`,
      onchange: (event) => ctx.toggleAllStatuses(event.target.checked),
    });
    allToggle.indeterminate = selected.length > 0 && !allSelected;
    const statusWrap = h("div", { class: "type-filter" });
    for (const id of statusBase) {
      const on = selected.includes(id);
      statusWrap.appendChild(railChip(ctx, h("button", {
        type: "button", class: `type-chip ${on ? "on" : ""}`.trim(),
        "aria-pressed": String(on), dataset: { filterGroup: "statuses", value: id },
        onclick: () => ctx.toggleStatus(id, statusBase),
      }, statusLabel(id),
        h("span", { class: "n" }, facets.statuses?.[id] ?? 0)), "statuses", statusBase, id));
    }
    host.appendChild(section([
      h("span", null, t("filters.status")),
      h("label", { class: "type-all-toggle" }, allToggle, t("filters.all")),
    ], statusWrap));
  }

  const importanceBase = [...new Set([
    ...(ctx.S.vocab?.importance || []).map((item) => item.id),
    ...Object.keys(facets.importance || {}),
  ])];
  if (importanceBase.length) {
    const selected = selectedImportance(state.filters, importanceBase);
    const allSelected = importanceBase.every((value) => selected.includes(value));
    const allToggle = h("input", {
      type: "checkbox", checked: allSelected,
      "aria-label": `${t("filters.all")} ${t("filters.importance")}`,
      onchange: (event) => ctx.toggleAllImportance(event.target.checked),
    });
    allToggle.indeterminate = selected.length > 0 && !allSelected;
    const importanceWrap = h("div", { class: "type-filter" });
    for (const id of importanceBase) {
      const on = selected.includes(id);
      importanceWrap.appendChild(railChip(ctx, h("button", {
        type: "button", class: `type-chip ${on ? "on" : ""}`.trim(),
        "aria-pressed": String(on), dataset: { filterGroup: "importance", value: id },
        onclick: () => ctx.toggleImportance(id, importanceBase),
      }, impLabel(id),
        h("span", { class: "n" }, facets.importance?.[id] ?? 0)), "importance", importanceBase, id));
    }
    host.appendChild(section([
      h("span", null, t("filters.importance")),
      h("label", { class: "type-all-toggle" }, allToggle, t("filters.all")),
    ], importanceWrap));
  }

  host.appendChild(assigneeFilterSection(ctx, facets));

  // Time and graph options live above the tag cloud; tags are the longest
  // section and should not push these controls off-screen.
  host.appendChild(section(t("filters.time"), timeFilterControl(state, ctx, facets)));
  if (ctx.setMinLinks) host.appendChild(minLinksSection(state, ctx, facets, base));
  host.appendChild(section(t("filters.graph_options"), h("div", { class: "filter-check-list" },
    h("label", { class: "filter-check" },
      h("input", { type: "checkbox", checked: state.filters.roots ? true : undefined,
        onchange: (e) => ctx.setFilter("roots", e.target.checked) }),
      h("span", null, t("filters.top_level"))),
    h("label", { class: "filter-check" },
      h("input", { type: "checkbox", checked: state.filters.context ? true : undefined,
        onchange: (e) => ctx.setFilter("context", e.target.checked) }),
      h("span", null, t("map.context")),
      h("span", { class: "filter-check-hint" }, t("filters.graph_hint"))))));

  // Tag namespaces
  host.appendChild(h("div", { class: "tag-filter-hint" }, t("filters.tag_logic_hint")));
  const namespaces = facets.namespaces || {};
  const groupNames = Object.keys(namespaces).sort((a, b) => {
    // "needs" (Needs you, set by ARK) leads; then the usual research namespaces.
    const priority = ["needs", "marker", "topic", "stage", "role", "component", "protocol", "outcome", "channel", "venue", "quality", "risk", "gate", "system"];
    const ai = priority.indexOf(a), bi = priority.indexOf(b);
    return (ai < 0 ? 50 : ai) - (bi < 0 ? 50 : bi) || a.localeCompare(b);
  });
  // Line tags ("branch:a/b") show as a tree (tag-tree.js).
  const linePrefix = state.project?.settings?.branches?.prefix || "branch";
  for (const ns of groupNames) {
    const isNeeds = ns === "needs";
    const values = isNeeds ? sortNeedsValues(namespaces[ns] || []) : (namespaces[ns] || []);
    if (!values.length) continue;
    const selectedInNs = values.some((value) => state.filters.tags.includes(value.tag));
    const unsetOn = (state.filters.tagsUnset || []).includes(ns);
    const expanded = railGroupOpen.has(ns) ? railGroupOpen.get(ns) : (values.length <= 10 || selectedInNs || unsetOn);
    if (ns === "marker") {
      host.appendChild(renderFullModeMarkerFilterGroup({
        values, unsetCount: facets.unset?.marker ?? 0, selectedTags: state.filters.tags, tagsUnset: state.filters.tagsUnset || [],
        onToggleTag: (tag, el) => ctx.toggleFilterValue("tags", tag, el), onToggleUnset: (n) => ctx.toggleFilterValue("tagsUnset", n),
        attachRailChip: (chip, grp, base, val) => railChip(ctx, chip, grp, base, val), openDefault: expanded, onToggleOpen: (open) => railGroupOpen.set(ns, open),
      }));
      continue;
    }
    const details = h("details", { class: "tag-filter-wrap", open: expanded ? true : undefined });
    if (isNeeds) details.dataset.ns = "needs";
    details.appendChild(h("summary", {
      dataset: { focusKey: `ns:${ns}` },
      // The click toggles `open` after this handler runs (Enter/Space too).
      onclick: () => railGroupOpen.set(ns, !details.open),
    }, `${isNeeds ? t("needs.group") : ns === linePrefix ? t("needs.filter.branch") : nsLabel(ns)} (${values.length})`));
    if (ns === linePrefix) {
      details.appendChild(lineFilterTree(ctx, state, facets, ns, values));
      host.appendChild(details);
      continue;
    }
    const list = h("div", { class: "tag-filter-cloud" });
    const tagBase = values.map((item) => item.tag);
    for (const value of values.slice(0, 20)) {
      list.appendChild(railChip(ctx, h("button", {
        class: `tag-filter ${state.filters.tags.includes(value.tag) ? "on" : ""}`.trim(),
        title: value.tag, dataset: { filterGroup: `tag:${ns}`, value: value.tag },
        onclick: (event) => ctx.toggleFilterValue("tags", value.tag, event.currentTarget),
      }, h("span", { class: "tag-value" }, isNeeds ? t(`needs.value.${value.value}`) : value.value),
      h("span", { class: "n" }, value.count)), `tag:${ns}`, tagBase, value.tag));
    }
    const unsetCount = facets.unset?.[ns] ?? 0;
    list.appendChild(h("button", {
      class: `tag-filter unset-filter ${unsetOn ? "on" : ""}`.trim(),
      title: t("filters.unset_hint"), dataset: { focusKey: `unset:${ns}` },
      onclick: () => ctx.toggleFilterValue("tagsUnset", ns),
    }, h("span", { class: "tag-value" }, isNeeds ? `∅ ${t("needs.unset")}` : `∅ ${t("filters.unset")}`),
    h("span", { class: "n" }, unsetCount)));
    details.appendChild(list);
    host.appendChild(details);
  }

  // Selected tags (including virtual "unset" values), at the bottom: a chip
  // that appears above the groups would shift what the user is clicking.
  if (state.filters.tags.length || state.filters.tagsUnset?.length) {
    const chips = h("div", { class: "chips", style: { marginBottom: "4px" } },
      state.filters.tags.map((tag) => {
        const mk = formatSelectedMarkerTag(tag);
        const label = mk ? [h("span", { class: "bm-rail-glyph", style: { color: mk.color } }, mk.iconEl), " ", mk.label]
          : [tag.startsWith("needs:") ? `${t("needs.group")}: ${t(`needs.value.${tag.slice(6)}`)}` : tag];
        return h("span", { class: "chip on", title: t("action.remove"), onclick: () => ctx.toggleFilterValue("tags", tag) }, ...label, h("span", { style: { opacity: ".8" } }, "×"));
      }),
      (state.filters.tagsUnset || []).map((ns) => h("span", {
        class: "chip on unset-chip", title: t("action.remove"), onclick: () => ctx.toggleFilterValue("tagsUnset", ns),
      }, ns === "needs" ? `∅ ${t("needs.group")}` : ns === "marker" ? `∅ ${t("bookmarks.rail_title")}` : `∅ ${ns}`, h("span", { style: { opacity: ".8" } }, "×"))));
    host.appendChild(section(t("filters.tags"), chips));
  }
}

// The line tags of the rail as a tree: a parent row selects its own tag and
// every tag below it; tags stay an include list OR-ed within the namespace.
function lineFilterTree(ctx, state, facets, ns, values) {
  const pre = `${ns}:`;
  const roots = buildTagTree(values.map((value) => ({ path: value.value, n: value.count })));
  const selected = state.filters.tags || [];
  const mine = selected.filter((tag) => tag.startsWith(pre));
  const unsetOn = (state.filters.tagsUnset || []).includes(ns);
  const isOn = (path) => mine.includes(pre + path);
  const setLines = (paths, { dropUnset = false } = {}) => {
    if (dropUnset) state.filters.tagsUnset = (state.filters.tagsUnset || []).filter((item) => item !== ns);
    ctx.setFilter("tags", [...selected.filter((tag) => !tag.startsWith(pre)), ...paths.map((path) => pre + path)]);
  };
  const minePaths = mine.map((tag) => tag.slice(pre.length));
  const allPaths = treePaths(roots);
  const menuNext = (action, item) => {
    if (action === "only") return subtreePaths(item);
    if (action === "all") return [];
    return allPaths.filter((path) => !minePaths.includes(path));
  };
  return tagTree({
    roots, isOn, prefix: pre,
    foldKey: `rail:${state.project?.id || "local"}:${ns}`,
    onToggle: (paths, on) => setLines(applyToggle(minePaths, paths, on)),
    all: {
      label: t("filters.all"), checked: !mine.length && !unsetOn,
      onChange: () => setLines([], { dropUnset: true }),
    },
    extra: [{
      key: "unset", label: `∅ ${t("filters.unset")}`, title: t("filters.unset_hint"),
      n: facets.unset?.[ns] ?? 0, on: unsetOn, toggle: () => ctx.toggleFilterValue("tagsUnset", ns),
    }],
    rowMenu: (el, item) => attachChipGroupMenu(el, {
      can: (action) => {
        const next = menuNext(action, item);
        if (action === "invert" && !next.length) return false;
        return next.length !== minePaths.length || next.some((path) => !minePaths.includes(path));
      },
      run: (action) => setLines(menuNext(action, item), { dropUnset: action === "only" }),
    }),
  });
}

// Min. links: nodes with at least N links (in + out edges in the project
// graph, or the topic's own links on a topic page).  0 = no filter.
function minLinksSection(state, ctx, facets, base) {
  const value = Math.max(0, Math.floor(Number(state.filters.minLinks) || 0));
  const scopeMax = Number.isFinite(facets.links_max) ? facets.links_max
    : (state.graphIndex?.maxDegree?.(base) ?? 0);
  // A saved value above the current maximum stays visible (and removable).
  const max = Math.max(scopeMax, value);
  const valueLabel = h("span", { class: "min-links-value" });
  const input = h("input", {
    type: "range", class: "min-links-input", min: "0", max: String(max), step: "1", value: String(value),
    disabled: max === 0 ? true : undefined, "aria-label": t("filters.min_links"),
    dataset: { focusKey: "min-links" },
  });
  const paint = (n) => {
    valueLabel.textContent = n > 0 ? `≥ ${n}` : t("filters.any");
    input.style.setProperty("--fill", `${max ? (n / max) * 100 : 0}%`);
    input.setAttribute("aria-valuetext", n > 0 ? t("filters.links_chip", { n }) : t("filters.any"));
  };
  let timer = 0;
  let last = 0;
  input.addEventListener("input", () => {
    const n = Number(input.value) || 0;
    paint(n);
    clearTimeout(timer);
    // Throttled like the time slider: paint now, then at most every 50 ms.
    const run = () => { last = performance.now(); ctx.setMinLinks(n, { live: true }); };
    if (performance.now() - last >= 50) run();
    else timer = setTimeout(run, 50);
  });
  input.addEventListener("change", () => {
    clearTimeout(timer);
    ctx.setMinLinks(Number(input.value) || 0);
  });
  paint(value);
  const chip = value > 0 ? h("button", {
    type: "button", class: "chip on min-links-chip", title: t("action.remove"),
    dataset: { focusKey: "min-links-chip" },
    onclick: () => ctx.setMinLinks(0),
  }, t("filters.links_chip", { n: value }), h("span", { style: { opacity: ".8" } }, "×")) : null;
  return h("div", { class: "rail-section min-links" },
    h("div", { class: "rail-label" }, h("span", null, t("filters.min_links")), chip),
    h("div", { class: "min-links-row" }, input, valueLabel),
    h("div", { class: "min-links-scale" },
      h("span", null, "0"),
      h("span", null, max === 0 ? t("filters.no_links") : t("filters.links_max", { n: max }))));
}

function timeFilterControl(state, ctx, facets) {
  // Activity needs the app's activity data (app.js setActivityMin).
  const modes = ["all", "timeline", "recent", "overdue", ...(ctx.setActivityMin ? ["activity"] : [])];
  const mode = modes.includes(state.filters.timeMode) ? state.filters.timeMode : "all";
  const modeButton = (key, label) => h("button", {
    type: "button", class: `time-mode-btn ${mode === key ? "on" : ""}`.trim(),
    "aria-pressed": String(mode === key),
    onclick: () => ctx.setTimeMode?.(key),
  }, label);
  const head = h("div", { class: "time-mode-row" },
    modeButton("all", t("filters.time_mode.all")),
    modeButton("timeline", t("filters.time_mode.timeline")),
    modeButton("recent", t("filters.time_mode.recent")),
    modeButton("overdue", t("filters.time_mode.overdue")),
    ctx.setActivityMin ? modeButton("activity", t("filters.time_mode.activity")) : null);
  let body;
  if (mode === "timeline") {
    body = timeRangeControl(state, ctx, facets);
  } else if (mode === "recent") {
    const recent = [1, 3, 7, 14, 30];
    body = h("div", { class: "recent-days" },
      h("span", { class: "recent-days-label" }, t("filters.recent_days")),
      recent.map((days) => h("button", {
        type: "button",
        class: `recent-day-btn ${Number(state.filters.recentDays) === days ? "on" : ""}`.trim(),
        "aria-pressed": String(Number(state.filters.recentDays) === days),
        onclick: () => ctx.setRecentDays?.(days),
      }, days === 1 ? t("filters.one_day") : `${days} ${t("filters.days")}`)));
  } else if (mode === "overdue") {
    body = h("div", { class: "time-range-empty" }, t("filters.overdue_hint"));
  } else if (mode === "activity") {
    body = activityFilterControl(state, ctx);
  } else {
    body = h("div", { class: "time-range-empty" }, t("filters.all_time"));
  }
  return h("div", { class: "time-filter" }, head, body);
}

// Time > Activity: hide nodes whose activity score (0..1, the graph's
// Activity model and settings) is below the slider's value.
function activityFilterControl(state, ctx) {
  ctx.ensureActivityData?.();
  const raw = Number(state.filters.activityMin);
  const value = Number.isFinite(raw) ? Math.min(1, Math.max(0, raw)) : 0;
  const fmt = (v) => v.toFixed(2);
  const valueLabel = h("div", { class: "activity-filter-value" });
  const ageLabel = h("div", { class: "activity-filter-age" });
  const input = h("input", {
    type: "range", class: "min-links-input activity-filter-input", min: "0", max: "1", step: "0.05", value: String(value),
    "aria-label": t("filters.time_mode.activity"), dataset: { focusKey: "activity-min" },
  });
  const paint = (v, n = state.total) => {
    const count = Number.isFinite(Number(n)) ? Number(n) : 0;
    valueLabel.textContent = v > 0 ? t("filters.activity_value", { v: fmt(v), n: count }) : t("filters.activity_off", { n: count });
    input.style.setProperty("--fill", `${v * 100}%`);
    input.setAttribute("aria-valuetext", valueLabel.textContent);
    const age = v > 0 ? ctx.activityFilterInfo?.(v)?.ageDays : null;
    ageLabel.textContent = age === null || age === undefined ? ""
      : age <= 0 ? t("filters.activity_now")
        : t("filters.activity_age", { n: age >= 10 ? Math.round(age) : age });
    ageLabel.classList.toggle("hidden", !ageLabel.textContent);
  };
  let timer = 0;
  let last = 0;
  const apply = (v, live) => Promise.resolve(ctx.setActivityMin(v, { live }))
    .then(() => { if (live && Number(input.value) === v) paint(v, S.total); })
    .catch(() => {});
  input.addEventListener("input", () => {
    const v = Number(input.value) || 0;
    paint(v);
    clearTimeout(timer);
    // Throttled like Min. links: paint now, filter at most every 50 ms.
    const run = () => { last = performance.now(); apply(v, true); };
    if (performance.now() - last >= 50) run();
    else timer = setTimeout(run, 50);
  });
  input.addEventListener("change", () => {
    clearTimeout(timer);
    apply(Number(input.value) || 0, false);
  });
  paint(value);
  const settings = ctx.activityFilterInfo?.(value)?.settings;
  const basis = settings ? t("filters.activity_basis", {
    source: t(settings.source === "count" ? "graph.activity.source_count" : "graph.activity.source_last"),
    curve: t(`graph.activity.curve_${settings.curve}`),
    days: t(settings.days === 1 ? "graph.activity.day_one" : "graph.activity.day_n", { n: settings.days }),
  }) : "";
  return h("div", { class: "activity-filter" },
    valueLabel,
    h("div", { class: "min-links-row" }, input),
    h("div", { class: "min-links-scale activity-filter-scale" }, h("span", null, "0"), h("span", null, "1")),
    ageLabel,
    basis ? h("div", { class: "activity-filter-basis" }, basis) : null);
}

function timeRangeControl(state, ctx, facets) {
  const info = facets.time || {};
  const HOUR = 3_600_000;
  const asMs = (value, endOfDay = false) => {
    const text = String(value || "").trim();
    if (!text) return NaN;
    if (/^\d{4}-\d{2}-\d{2}$/.test(text)) {
      const [year, month, day] = text.split("-").map(Number);
      // Date-only ARK values are calendar dates in the viewer's timezone, not
      // UTC midnight.  Keeping them local makes the slider labels intuitive.
      return new Date(year, month - 1, day,
        endOfDay ? 23 : 0, endOfDay ? 59 : 0, endOfDay ? 59 : 0,
        endOfDay ? 999 : 0).getTime();
    }
    return Date.parse(text);
  };
  let minMs = asMs(info.min, false);
  let maxMs = asMs(info.max, true);
  if (!Number.isFinite(minMs) || !Number.isFinite(maxMs)) {
    minMs = Infinity; maxMs = -Infinity;
    for (const unit of state.units || []) {
      const s = asMs(unit.start_at, false);
      const e = asMs(unit.end_at, true);
      if (Number.isFinite(s)) minMs = Math.min(minMs, s);
      if (Number.isFinite(e)) maxMs = Math.max(maxMs, e);
      if (Number.isFinite(s) && !Number.isFinite(e)) maxMs = Math.max(maxMs, s);
      if (Number.isFinite(e) && !Number.isFinite(s)) minMs = Math.min(minMs, e);
    }
  }
  if (!Number.isFinite(minMs) || !Number.isFinite(maxMs)) {
    return h("div", { class: "time-range-empty" }, t("filters.no_dates"));
  }
  if (maxMs < minMs) [minMs, maxMs] = [maxMs, minMs];

  // Keep the full data extent, but expose it at hourly resolution.  The
  // slider is in epoch hours, not days, so dragging can select e.g. 14:00.
  const minHour = Math.floor(minMs / HOUR);
  const maxHour = Math.ceil(maxMs / HOUR);
  const span = Math.max(1, maxHour - minHour);
  const clamp = (value) => Math.max(minHour, Math.min(maxHour, Number(value) || minHour));
  const hourOf = (value) => {
    const ms = asMs(value, false);
    return Number.isFinite(ms) ? Math.floor(ms / HOUR) : minHour;
  };
  const endHourOf = (value) => {
    const ms = asMs(value, true);
    return Number.isFinite(ms) ? Math.ceil(ms / HOUR) : maxHour;
  };
  let startHour = clamp(state.filters.from ? hourOf(state.filters.from) : minHour);
  let endHour = clamp(state.filters.to ? endHourOf(state.filters.to) : maxHour);
  if (endHour < startHour) endHour = startHour;

  const fill = h("div", { class: "time-range-fill" });
  const fromLabel = h("span", { class: "time-range-value" });
  const toLabel = h("span", { class: "time-range-value" });
  const fromInput = h("input", {
    type: "range", class: "time-range-input from", min: String(minHour), max: String(maxHour),
    step: "1", value: String(startHour), "aria-label": t("filters.time"),
  });
  const toInput = h("input", {
    type: "range", class: "time-range-input to", min: String(minHour), max: String(maxHour),
    step: "1", value: String(endHour), "aria-label": t("filters.time"),
  });
  let timer = 0;
  let lastLiveRun = 0;
  const emit = (from, to, live) => {
    clearTimeout(timer);
    const run = () => ctx.setTimeRange?.(from, to, { repaint: false, repaintRail: !live });
    if (!live) {
      run();
      return;
    }
    // Throttle, do not debounce: while the pointer is moving we still paint
    // immediately, then at most once per 50 ms.  A debounce would wait until
    // the drag pauses or the pointer is released.
    const now = performance.now();
    if (now - lastLiveRun >= 50) {
      lastLiveRun = now;
      run();
    } else {
      timer = setTimeout(() => {
        lastLiveRun = performance.now();
        run();
      }, 50);
    }
  };
  const sync = (apply = false, source = null, live = false) => {
    startHour = clamp(fromInput.value);
    endHour = clamp(toInput.value);
    if (source === fromInput && startHour > endHour) endHour = startHour;
    if (source === toInput && endHour < startHour) startHour = endHour;
    fromInput.value = String(startHour);
    toInput.value = String(endHour);
    const left = ((startHour - minHour) / span) * 100;
    const right = ((maxHour - endHour) / span) * 100;
    fill.style.left = `${left}%`;
    fill.style.right = `${right}%`;
    const fromDate = new Date(startHour * HOUR);
    const toDate = new Date(endHour * HOUR);
    fromLabel.textContent = fmtDateTime(fromDate.toISOString());
    toLabel.textContent = fmtDateTime(toDate.toISOString());
    if (apply) {
      const from = startHour <= minHour ? "" : fromDate.toISOString();
      const to = endHour >= maxHour ? "" : new Date(endHour * HOUR + HOUR - 1).toISOString();
      emit(from, to, live);
    }
  };
  fromInput.addEventListener("input", () => sync(true, fromInput, true));
  toInput.addEventListener("input", () => sync(true, toInput, true));
  fromInput.addEventListener("change", () => sync(true, fromInput, false));
  toInput.addEventListener("change", () => sync(true, toInput, false));
  const reset = h("button", {
    class: "time-range-reset", type: "button", title: t("filters.any_time"),
    onclick: () => {
      clearTimeout(timer);
      startHour = minHour; endHour = maxHour;
      sync(false);
      ctx.setTimeRange?.("", "", { repaint: true, repaintRail: true });
    },
  }, t("filters.all_time"));
  sync(false);
  return h("div", { class: "time-range" },
    h("div", { class: "time-range-labels" }, fromLabel, h("span", { class: "time-range-dash" }, "–"), toLabel),
    h("div", { class: "time-range-track" },
      h("div", { class: "time-range-rail" }), fill, fromInput, toInput),
    h("div", { class: "time-range-foot" },
      h("span", { class: "time-range-hint" }, info.undated ? `${info.undated} ${t("filters.undated")}` : ""),
      reset));
}

function railTabs(state, ctx) {
  const count = state.infoHubData?.total;
  return h("div", { class: "rail-tabs" },
    h("button", {
      class: `rail-tab ${state.filterTab !== "infohub" ? "on" : ""}`.trim(),
      onclick: () => ctx.setFilterTab("ark"),
    }, "ARK"),
    h("button", {
      class: `rail-tab ${state.filterTab === "infohub" ? "on" : ""}`.trim(),
      onclick: () => ctx.setFilterTab("infohub"),
    }, isArkSource(state.importSource) ? (state.importSourceName || "ARK") : "InfoHub", // i18n-ignore: product names
    !isArkSource(state.importSource) && count != null ? h("span", { class: "n" }, count) : null));
}

// The InfoHub dataset path: a path the server opens (this computer when ARK
// runs locally).  Kept in this browser (ark.infoHubPath); empty = auto-detect.
function infoHubPathField(ctx, pathInUse) {
  const state = ctx.S;
  const input = h("input", {
    class: "filter-input ih-path-input", value: state.infoHubPath || "", spellcheck: "false",
    placeholder: t("filters.infohub.path_auto"), "data-infohub-path": "",
    "aria-label": t(state.session?.local ? "filters.infohub.path_local" : "filters.infohub.path_server"),
  });
  const apply = (value) => {
    const path = rememberInfoHubPath(globalThis.localStorage, value);
    if (path === (state.infoHubPath || "") && state.infoHubData) return;
    state.infoHubPath = path;
    state.infoHubData = null;
    ctx.refresh();
  };
  input.addEventListener("keydown", (event) => { if (event.key === "Enter") apply(input.value); });
  return h("div", { class: "rail-section ih-path-field" },
    h("label", { class: "rail-label" }, t(state.session?.local ? "filters.infohub.path_local" : "filters.infohub.path_server")),
    h("div", { class: "ih-path-row" }, input,
      h("button", { class: "btn sm", type: "button", onclick: () => apply(input.value) }, t("filters.infohub.path_apply")),
      state.infoHubPath ? h("button", {
        class: "btn sm ghost", type: "button", title: t("filters.infohub.path_auto"),
        onclick: () => { input.value = ""; apply(""); },
      }, t("filters.infohub.path_reset")) : null),
    pathInUse);
}

function renderInfoHubRail(host, ctx) {
  const state = ctx.S;
  const filters = state.infoHubFilters || (state.infoHubFilters = {
    q: "", kinds: ["topic"], tags: [], status: "", days: 3, mine: false,
    roots: false, context: false, connected: false, order: "activity",
  });
  let data = state.infoHubData;
  const refresh = () => ctx.refresh();
  const updateGraph = () => {
    // The rail or, in the workbench, the view around it scrolls.
    const scroller = scrollParent(host);
    const top = scroller.scrollTop;
    if (typeof ctx.updateInfoHubGraph === "function") {
      ctx.updateInfoHubGraph();
      requestAnimationFrame(() => { scroller.scrollTop = top; });
    } else {
      ctx.refresh();
    }
  };
  const head = h("div", { class: "ih-head" },
    h("div", null,
      h("div", { class: "ih-title" }, t("filters.infohub.title")),
      h("div", { class: "ih-path" }, data?.path ? data.path.split(/[\\/]/).slice(-2).join("/") : t("filters.infohub.read_only_source"))),
    h("div", { class: "row tight" },
      h("span", { class: "pill" }, data ? `${data.total}` : "-"),
      h("button", {
        class: "icon-btn", title: t("action.close"),
        style: { display: window.innerWidth <= 980 ? "grid" : "none" },
        onclick: () => { state.railOpen = false; host.classList.remove("open"); ctx.closeFilters?.(); },
      }, icon("x"))));
  host.appendChild(head);
  host.appendChild(h("div", { class: "ih-hint" }, t("ideas.infohub_hint")));
  const pathInUse = h("div", { class: "ih-path-in-use" }, data?.path ? t("filters.infohub.path_in_use", { path: data.path }) : "");
  host.appendChild(infoHubPathField(ctx, pathInUse));

  const search = h("input", {
    class: "filter-input", value: filters.q, placeholder: t("filters.keyword"),
    onkeydown: (e) => { if (e.key === "Enter") { filters.q = e.target.value.trim(); updateGraph(); } },
  });
  const kinds = h("div", { class: "ih-kinds" });
  const tagWrap = h("div", { class: "ih-tag-filter" });
  const status = h("div", { class: "ih-loading" });

  function renderKinds() {
    clear(kinds);
    kinds.appendChild(h("button", {
      class: `ih-kind ${filters.kinds.length ? "" : "on"}`.trim(),
      onclick: () => { filters.kinds = []; renderKinds(); updateGraph(); },
    }, t("action.all")));
    for (const item of data?.kinds || []) {
      const on = filters.kinds.includes(item.kind);
      kinds.appendChild(h("button", {
        class: `ih-kind ${on ? "on" : ""}`.trim(),
        style: { "--kind-color": KIND_COLORS[item.kind] || "#94a3b8" },
        onclick: () => {
          filters.kinds = on ? filters.kinds.filter((kind) => kind !== item.kind) : [...filters.kinds, item.kind];
          renderKinds();
          updateGraph();
        },
      }, h("i", { class: "ih-kind-dot" }), item.kind, h("span", { class: "n" }, item.count)));
    }
  }

  function renderTags() {
    const tagScroll = tagWrap.scrollTop;
    clear(tagWrap);
    const selected = filters.tags || [];
    const toggleTag = (tag) => {
      filters.tags = selected.includes(tag)
        ? selected.filter((value) => value !== tag)
        : [...selected, tag];
      renderTags();
      updateGraph();
    };
    if (selected.length) {
      tagWrap.appendChild(h("details", { class: "ih-tag-group", open: true },
        h("summary", { class: "ih-tag-ns" }, t("filters.infohub.selected"), h("span", { class: "n" }, selected.length)),
        h("div", { class: "ih-tag-row" }, ...selected.map((tag) => h("button", {
          class: "ih-tag on", title: t("filters.infohub.remove_tag", { tag }),
          onclick: () => { filters.tags = selected.filter((value) => value !== tag); renderTags(); updateGraph(); },
        }, tag, h("span", { class: "n" }, "×"))))));
    }
    const groups = new Map();
    for (const item of data?.tags || []) {
      const namespace = item.tag.split(":", 1)[0] || "tag";
      if (!groups.has(namespace)) groups.set(namespace, []);
      groups.get(namespace).push(item);
    }
    for (const [namespace, items] of groups) {
      const groupSelected = items.some((item) => selected.includes(item.tag));
      tagWrap.appendChild(h("details", {
        class: "ih-tag-group",
        open: groupSelected ? true : undefined,
      },
        h("summary", { class: "ih-tag-ns", title: namespace === "source" ? t("filters.infohub.source_hint") : namespace },
          `${namespace}:`, h("span", { class: "n" }, items.length)),
        h("div", { class: "ih-tag-row" }, ...items.map((item) => {
          const on = selected.includes(item.tag);
          const value = item.tag.startsWith(namespace + ":") ? item.tag.slice(namespace.length + 1) : item.tag;
          return h("button", {
            class: `ih-tag ${on ? "on" : ""}`.trim(), title: item.tag,
            "aria-pressed": on ? "true" : "false",
            onclick: () => toggleTag(item.tag),
          }, value, h("span", { class: "n" }, item.count));
        }))));
    }
    tagWrap.scrollTop = tagScroll;
  }

  const statusSel = h("select", { class: "select", onchange: (e) => { filters.status = e.target.value; updateGraph(); } },
    h("option", { value: "" }, t("filters.infohub.open_done")),
    h("option", { value: "open", selected: filters.status === "open" ? true : undefined }, t("status.open")),
    h("option", { value: "done", selected: filters.status === "done" ? true : undefined }, t("status.done")),
    h("option", { value: "dropped", selected: filters.status === "dropped" ? true : undefined }, t("filters.infohub.ignored")),
    h("option", { value: "all", selected: filters.status === "all" ? true : undefined }, t("filters.infohub.all_statuses")));
  statusSel.value = filters.status || "";
  const maxDays = Math.max(1, Number(state.infoHubMaxDays) || Number(data?.max_days) || 365);
  const daysValue = h("span", { class: "ih-days-value" }, filters.days ? t("filters.infohub.n_days", { n: filters.days }) : t("filters.any_time"));
  const daysRange = h("input", {
    type: "range", min: "0", max: String(maxDays), step: "0.5", value: String(Math.max(0, Math.min(maxDays, Number(filters.days) || 0))),
    oninput: (e) => {
      const value = Number(e.target.value);
      daysNumber.value = String(value);
      daysValue.textContent = value ? t("filters.infohub.n_days", { n: value }) : t("filters.any_time");
    },
    onchange: (e) => { filters.days = Number(e.target.value) || 0; updateGraph(); },
  });
  const daysNumber = h("input", {
    type: "number", min: "0", max: String(maxDays), step: "0.1", value: String(Number(filters.days) || 0),
    onchange: (e) => {
      const value = Math.max(0, Math.min(maxDays, Number(e.target.value) || 0));
      e.target.value = String(value);
      daysRange.value = String(value);
      daysValue.textContent = value ? t("filters.infohub.n_days", { n: value }) : t("filters.any_time");
      filters.days = value;
      updateGraph();
    },
  });
  const scopeSel = h("select", { class: "select", onchange: (e) => { filters.mine = e.target.value === "mine"; updateGraph(); } },
    h("option", { value: "all", selected: filters.mine ? undefined : true }, t("filters.infohub.everything")),
    h("option", { value: "mine", selected: filters.mine ? true : undefined }, t("filters.infohub.for_me")));
  scopeSel.value = filters.mine ? "mine" : "all";
  const orderSel = h("select", { class: "select", onchange: (e) => { filters.order = e.target.value; updateGraph(); } },
    h("option", { value: "activity", selected: filters.order === "activity" ? true : undefined }, t("filters.infohub.order_activity")),
    h("option", { value: "oldest", selected: filters.order === "oldest" ? true : undefined }, t("filters.infohub.order_oldest")),
    h("option", { value: "due", selected: filters.order === "due" ? true : undefined }, t("filters.infohub.order_due")),
    h("option", { value: "created", selected: filters.order === "created" ? true : undefined }, t("filters.infohub.order_created")),
    h("option", { value: "title", selected: filters.order === "title" ? true : undefined }, t("filters.infohub.order_title")));
  orderSel.value = filters.order || "activity";

  const onlyLinked = h("input", { type: "checkbox", checked: filters.connected !== false ? true : undefined,
    onchange: (e) => { filters.connected = e.target.checked; updateGraph(); } });
  const rootsOnly = h("input", { type: "checkbox", checked: filters.roots ? true : undefined,
    onchange: (e) => { filters.roots = e.target.checked; updateGraph(); } });
  const withContext = h("input", { type: "checkbox", checked: filters.context ? true : undefined,
    onchange: (e) => { filters.context = e.target.checked; updateGraph(); } });

  async function load() {
    status.textContent = t("action.loading");
    try {
      state.infoHubData = await api.infoHubBrowse({
        path: state.infoHubPath, q: filters.q, kind: (filters.kinds || []).join(","),
        tags: (filters.tags || []).join(","), status: filters.status,
        days: filters.days, mine: filters.mine ? 1 : 0, roots: filters.roots ? 1 : 0,
        order: filters.order, limit: 1,
      });
      data = state.infoHubData;
      pathInUse.textContent = data.path ? t("filters.infohub.path_in_use", { path: data.path }) : "";
      if (data.max_days) {
        state.infoHubMaxDays = data.max_days;
        daysRange.max = String(data.max_days);
        daysNumber.max = String(data.max_days);
      }
      status.textContent = `${data.total} ${t("common.units")}`;
      renderKinds(); renderTags();
    } catch (err) {
      status.textContent = err.message;
    }
  }

  host.appendChild(h("div", { class: "rail-section" }, search));
  host.appendChild(h("div", { class: "rail-section" }, kinds,
    h("div", { class: "ih-selects" }, statusSel, scopeSel, orderSel),
    h("div", { class: "ih-days" }, h("div", { class: "rail-label" }, t("filters.infohub.activity_window")), daysValue,
      h("div", { class: "ih-days-controls" }, daysRange, daysNumber)),
    h("label", { class: "ih-only" }, onlyLinked, t("filters.infohub.only_linked")),
    h("label", { class: "ih-only" }, rootsOnly, t("filters.infohub.roots_only")),
    h("label", { class: "ih-only" }, withContext, t("filters.infohub.one_hop"))));
  host.appendChild(h("div", { class: "rail-section" },
    h("div", { class: "rail-label" }, t("common.tags")), tagWrap));
  host.appendChild(h("div", { class: "rail-section" }, status));
  host.appendChild(h("div", { class: "rail-foot" },
    h("button", { class: "btn ghost", onclick: () => ctx.openImport() }, t("import.title")),
    h("button", { class: "btn", onclick: refresh }, t("action.refresh"))));
  renderKinds(); renderTags();
  load();
}

function section(title, body) {
  return h("div", { class: "rail-section" },
    h("div", { class: "rail-label" }, title), body);
}

// -------------------------------------------------------------------- cards
export function unitCard(unit, ctx, { selected = false, onTag = null, showActions = true } = {}) {
  const rawTags = unit.tags || [];
  const venue = rawTags.find((tag) => tag.startsWith("venue:"))?.slice(6);
  const year = rawTags.find((tag) => tag.startsWith("year:"))?.slice(5);
  const tags = rawTags.filter((tag) => !/^(type|status|importance|venue|year):/.test(tag));
  const due = dueState(unit);
  const card = h("article", {
    class: `card click ${selected ? "selected" : ""}`.trim(),
    style: { "--type-color": typeColor(unit.type) },
    dataset: { unitRef: unit.uid || unit.id },
    onclick: (e) => {
      if (e.target.closest("button,a")) return;
      ctx.openUnit(unit.uid || unit.id, { x: e.clientX, y: e.clientY });
    },
  },
    h("span", { class: "type-accent" }),
    h("div", { class: "card-top" },
      typeBadge(unit.type), h("span", { class: "uid" }, unit.uid),
      h("span", { class: "right" }, statusPill(unit.status), impDot(unit.importance))),
    h("h3", { class: "card-title" }, unit.title),
    unit.excerpt || unit.body ? h("p", { class: "excerpt" }, (unit.excerpt || unit.body || "").slice(0, 240)) : null,
    unit.source_title ? h("div", { style: { marginTop: "5px" } },
      h("span", { class: "source-chip", title: unit.source_title }, icon("database", "sm"), unit.source_title)) : null,
    venue || year ? h("div", { class: "card-meta", style: { marginTop: "6px" } },
      icon("book", "sm"), [venue, year].filter(Boolean).join(" · ")) : null,
    tags.length ? h("div", { class: "tags" }, tags.slice(0, 7).map((tag) => tagChip(tag, { onClick: (e) => { e.stopPropagation(); onTag?.(tag); } }))) : null,
    h("div", { class: "card-meta" },
      unit.end_at ? h("span", { class: due === "overdue" ? "overdue" : "" }, `${t("common.due")} ${fmtDate(unit.end_at)}`) : null,
      unit.start_at && !unit.end_at ? h("span", null, fmtDate(unit.start_at)) : null,
      unit.out_count + unit.in_count ? h("span", null, linksLabel(unit.out_count + unit.in_count)) : null,
      unit.media?.length ? h("span", { class: "row tight" }, icon("image", "sm"), unit.media.length) : null,
      unit.assignees?.length ? h("span", { class: "assignees" }, unit.assignees.map((a) => avatarFor(a))) : null,
      assigneeChip(unit),
      h("span", { class: "right", style: { fontSize: "var(--fs-2xs)", color: "var(--mute)" } }, relativeTime(unit.updated_at))),
    showActions ? h("div", { class: "card-actions" },
      h("button", { class: "btn sm", onclick: (e) => { e.stopPropagation(); ctx.openUnit(unit.uid || unit.id); } }, t("action.open")),
      h("button", { class: "btn sm ghost", onclick: (e) => { e.stopPropagation(); ctx.openLink(unit); } }, icon("link", "sm"), t("action.connect")),
      canRunWithAgent(unit) ? h("button", { class: "btn sm ghost", "data-run-with-agent": "", "aria-haspopup": "menu", onclick: (e) => { e.stopPropagation(); (ctx.dispatchTaskSession ? ctx.dispatchTaskSession(unit, e.currentTarget) : openDispatchModal(ctx, unit)); } }, t("tasks.dispatch")) : null) : null);
  return card;
}

export function viewToggle(value, options, onChange) {
  return h("div", { class: "view-toggle" },
    options.map(([id, label, ic]) => h("button", {
      class: value === id ? "on" : "", onclick: () => onChange(id), title: label,
    }, ic ? icon(ic, "sm") : null, label)));
}

export function typeLegend(units) {
  const counts = new Map();
  for (const u of units) counts.set(u.type, (counts.get(u.type) || 0) + 1);
  return h("div", { class: "chips" }, [...counts.entries()].sort((a, b) => b[1] - a[1]).map(([type, n]) =>
    h("span", { class: "chip", style: { cursor: "default" } },
      h("i", { style: { width: "6px", height: "6px", borderRadius: "2px", background: typeColor(type), display: "inline-block" } }),
      typeLabel(type), h("span", { style: { color: "var(--mute)" } }, n))));
}

/** Open an ARK session in the Sessions view. */
export function openAgentSession(ctx, id) {
  if (!ctx?.S || !id) return;
  const app = ctx.base || ctx;
  const pid = ctx.S.project?.id || "";
  const select = () => {
    app.S.selectedSessionId = id;
    app.S.sessionThreadMode = "thread";
  };
  if (pid && app.S?.project?.id && pid !== app.S.project.id && ctx.openProject) {
    ctx.openProject(pid, "#/execute/sessions", { afterOpen: select });
    return;
  }
  select();
  if (ctx.base && ctx.openProject) {
    ctx.openProject(pid || app.S?.project?.id || "", "#/execute/sessions", { afterOpen: select });
    return;
  }
  if (ctx.navigateWorkspace) ctx.navigateWorkspace("execute", "sessions");
  else ctx.setTaskView?.("sessions");
}

/**
 * An agent's name with its short session id after it, muted (names can
 * repeat).  The tooltip has the full id; the id opens an ARK session.
 * `row` carries "session" / "agent_session" (agent_labels.go).
 */
export function agentNameEl(ctx, label, row = {}, { cls = "", tip = "" } = {}) {
  const id = sessionIdOf(row);
  const ark = arkSessionOf(row);
  const sid = !id ? null : ark && ctx?.S
    ? h("button", {
      class: "agent-session-id", type: "button", title: t("agents.open_session", { id: ark }),
      onclick: (event) => { event.stopPropagation(); openAgentSession(ctx, ark); },
    }, shortSessionId(id))
    : h("span", { class: "agent-session-id", title: id }, shortSessionId(id));
  return h("span", { class: `agent-name ${cls}`.trim(), title: tip || agentTitle(label, row) || undefined },
    h("span", { class: "agent-name-label" }, label), sid ? " · " : null, sid);
}

/**
 * Who did it, as an element when the server labelled the agent
 * (`row[labelKey]`, "Person/SessionShortName", with the session ids beside;
 * agent_labels.go), else as text: activity, replies, assignments.
 * `fallback` is the text for an unlabelled row (default actorLabel(actor)).
 */
export function actorEl(ctx, actor = "", row = {}, labelKey = "actor_label", fallback = null) {
  const label = row?.[labelKey];
  if (label && String(actor).startsWith("agent:")) return agentNameEl(ctx, actorLabel(actor, label), row);
  return fallback ?? actorLabel(String(actor || ""));
}

/**
 * A translated sentence with an element for {who} (or the `slot` given):
 * t(key) split around the name, so a labelled agent keeps its session id in
 * "{who} replied".
 */
export function tWho(key, who, params = {}, slot = "who") {
  if (who == null || typeof who !== "object") return [t(key, { ...params, [slot]: who ?? "" })];
  const mark = "\x01";
  return t(key, { ...params, [slot]: mark }).split(mark).flatMap((part, i) => (i ? [who, part] : [part])).filter((x) => x !== "");
}

/**
 * Who did it: `label` is the server's "Person/SessionShortName" of an agent
 * write (actor_label), else the actor as a name.
 */
export function actorLabel(actor = "", label = "") {
  if (label && String(actor).startsWith("agent:")) return String(label);
  if (actor.startsWith("agent:")) return actor.slice(6);
  if (actor === "human:ui") return t("common.you");
  // A user view plugin acting with the user's session (plugin-host.js).
  if (actor.startsWith("human:plugin:")) return t("plugins.actor", { id: actor.slice(13) });
  if (actor === "system" || actor.startsWith("system:")) return "ARK";
  if (actor.startsWith("import:")) return actor.slice(7);
  return displayName(actor);
}

export function attachGraphHeight(wrap, ctx, selector = ".graph-panel") {
  const target = wrap.querySelector(selector);
  if (!target) return wrap;
  const saved = Number(localStorage.getItem("ark.graphHeight"));
  if (saved >= 280) wrap.style.setProperty("--graph-h", `${saved}px`);
  const handle = h("div", {
    class: "graph-resize-handle",
    title: t("graph.resize_handle"),
    role: "separator",
    "aria-orientation": "horizontal",
  }, h("span", { class: "graph-resize-grip" }));
  let state = null;
  handle.addEventListener("pointerdown", (event) => {
    if (event.button !== 0) return;
    event.preventDefault();
    event.stopPropagation();
    state = { id: event.pointerId, y: event.clientY, height: target.getBoundingClientRect().height };
    handle.classList.add("active");
    try { handle.setPointerCapture(event.pointerId); } catch { /* ignore */ }
  });
  handle.addEventListener("pointermove", (event) => {
    if (!state || state.id !== event.pointerId) return;
    const max = Math.max(360, window.innerHeight - 120);
    const height = Math.max(300, Math.min(max, state.height + event.clientY - state.y));
    wrap.style.setProperty("--graph-h", `${height}px`);
  });
  const finish = (event) => {
    if (!state || state.id !== event.pointerId) return;
    const height = Math.round(target.getBoundingClientRect().height);
    state = null;
    handle.classList.remove("active");
    ctx.S.graphHeight = height;
    localStorage.setItem("ark.graphHeight", String(height));
  };
  handle.addEventListener("pointerup", finish);
  handle.addEventListener("pointercancel", finish);
  wrap.appendChild(handle);
  return wrap;
}
