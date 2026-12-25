// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0912: One-click idea/task dispatch to an existing or new agent session.
// Mounted inside openCreateUnit, unit-menu, inspector header, and top bars.

import { h, clear } from "./dom-core.js";
import { t, typeLabel } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import {
  isDispatchableUnit,
  isPrimaryDispatchUnit,
  isReassignDispatchUnit,
  pickDefaultDispatchTarget,
  dispatchTargetOptions,
  dispatchModeHint,
  handoffToast,
} from "./task-handoff-model.js";

const OPEN_AGENT_CONVERSATION = "ark:open-agent-conversation";
const UID_TYPE_PREFIX = { I: "idea", Q: "question", T: "task", C: "claim" };

export const QUICK_CREATE_TYPES = Object.freeze(["idea", "task", "question"]);

const QUICK_TYPE_ICONS = Object.freeze({
  idea: "bulb",
  task: "tasks",
  question: "markerQuestion",
});

/** Tailored localized title placeholder for quick-create modal types. */
export function quickCreatePlaceholder(type) {
  if (type === "idea") return t("create.quick_placeholder");
  if (type === "task") return t("create.quick_placeholder_task");
  if (type === "question") return t("create.quick_placeholder_question");
  return t("common.title");
}

/**
 * Segmented quick-type switcher (idea / task / question) mounted at the top
 * of the quick-create modal (T-0961). Syncs bidirectionally with `typeSel`.
 */
export function mountQuickTypeBar({ typeSel = null, initialType = "idea", onSelect = null } = {}) {
  const buttons = new Map();
  const sync = (currentType) => {
    for (const [id, btn] of buttons) {
      const active = id === currentType;
      btn.classList.toggle("is-active", active);
      btn.setAttribute("aria-pressed", active ? "true" : "false");
    }
  };
  const select = (nextType) => {
    if (typeSel && typeSel.value === nextType) {
      sync(nextType);
      onSelect?.(nextType);
      return;
    }
    if (typeSel) {
      typeSel.value = nextType;
      const isNative = typeof EventTarget === "function" && typeSel instanceof EventTarget;
      typeSel.dispatchEvent?.(isNative && typeof Event === "function"
        ? new Event("change", { bubbles: true })
        : { type: "change", bubbles: true });
    }
    sync(nextType);
    onSelect?.(nextType);
  };
  const pills = QUICK_CREATE_TYPES.map((id) => {
    const btn = h("button", {
      class: "qd-type-btn",
      type: "button",
      "data-quick-type": id,
      "aria-pressed": "false",
      onclick: () => select(id),
    }, icon(QUICK_TYPE_ICONS[id] || "bulb", "sm"), h("span", null, typeLabel(id)));
    buttons.set(id, btn);
    return btn;
  });
  const el = h("div", {
    class: "qd-type-bar",
    "data-quick-type-bar": "1",
    role: "group",
    "aria-label": t("create.quick_type_label"),
  }, ...pills);
  sync(typeSel?.value || initialType);
  return { el, sync, buttons };
}

function isDemoProject(project) {
  return Boolean(project?.demo || project?.id === "ark-demo");
}

function resolveUnitForDispatch(ctx, unit) {
  if (!unit) return null;
  if (unit.type) return unit;
  const uid = String(unit.uid || unit.id || "");
  if (!uid) return unit;
  if (ctx?.S?.detail?.uid === uid) return ctx.S.detail;
  const found = (ctx?.S?.units || []).find((item) => item?.uid === uid);
  if (found) return found;
  const prefix = uid.split("-")[0]?.toUpperCase();
  const inferred = UID_TYPE_PREFIX[prefix];
  return inferred ? { ...unit, type: inferred } : unit;
}

export function revealDispatchedSession(ctx, sessionId) {
  if (!sessionId) return;
  try {
    if (typeof CustomEvent === "function" && typeof window !== "undefined" && typeof window.dispatchEvent === "function") {
      const event = new CustomEvent(OPEN_AGENT_CONVERSATION, {
        detail: { to: "session", id: sessionId },
        cancelable: true,
      });
      if (!window.dispatchEvent(event)) return;
    }
  } catch { /* fall back to direct navigation */ }
  if (ctx?.S) {
    ctx.S.selectedSessionId = sessionId;
    ctx.S.sessionThreadMode = "thread";
  }
  if (ctx?.navigateWorkspace) ctx.navigateWorkspace("execute", "sessions");
  else if (ctx?.S) { ctx.S.taskView = "sessions"; ctx.refresh?.(); }
}

function setButtonText(btn, label) {
  if (!btn) return;
  const kids = btn.children || btn.childNodes || [];
  for (let i = kids.length - 1; i >= 0; i -= 1) {
    const child = kids[i];
    if (child && (child.tag === "#text" || child.nodeType === 3)) {
      child.textContent = label;
      return;
    }
  }
}

function parseTargetValue(value) {
  if (typeof value === "string" && value.startsWith("session:")) {
    return { kind: "session", id: value.slice(8) };
  }
  if (value === "new" || value === "none") return { kind: value };
  return { kind: "new_dialog" };
}

/**
 * Mounts the compact target-session picker + delivery mode toggle inside openCreateUnit.
 * Gracefully degrades to "new_dialog" when api.taskHandoffs is unavailable or returns empty.
 */
export function mountCreateDispatch({ ctx, typeSel, tagsInput, titleInput, bodyInput, startBtn, createBtn }) {
  let sessions = [];
  let options = dispatchTargetOptions([], t);
  let targetValue = "new_dialog";
  let mode = "queue";
  let userPicked = false;
  let visible = false;
  let fetched = false;
  let reqSeq = 0;
  let tagTimer = null;
  let lastBranchKey = "";
  let lastType = "";
  let activeStartBtn = startBtn || null;

  const targetSel = h("select", {
    class: "select qd-select",
    "data-qd-target": "1",
    "aria-label": t("dispatch.target_label"),
  });
  const queueBtn = h("button", {
    class: "qd-mode-btn is-active",
    type: "button",
    "data-qd-mode": "queue",
    onclick: () => setMode("queue"),
  }, t("dispatch.mode_queue"));
  const nowBtn = h("button", {
    class: "qd-mode-btn",
    type: "button",
    "data-qd-mode": "now",
    onclick: () => setMode("now"),
  }, t("dispatch.mode_now"));
  const modeRow = h("div", { class: "qd-mode-row", "data-qd-mode-row": "1", hidden: true },
    h("span", { class: "qd-mode-label" }, t("dispatch.mode_label")),
    h("div", { class: "qd-mode-group", role: "group", "aria-label": t("dispatch.mode_label") }, queueBtn, nowBtn));
  const hintEl = h("div", { class: "qd-hint", "data-qd-hint": "1", hidden: true });
  const el = h("div", { class: "qd-panel", "data-quick-dispatch": "1", hidden: true },
    h("div", { class: "qd-row" },
      h("label", { class: "qd-label" }, icon("send", "sm"), h("span", null, t("dispatch.target_label"))),
      targetSel),
    modeRow,
    hintEl);

  const extractBranchTags = () => String(tagsInput?.value || "")
    .split(",")
    .map((s) => s.trim())
    .filter((s) => s.startsWith("branch:"));

  const currentOption = () => options.find((o) => o.value === targetValue) || null;

  const syncUi = () => {
    const opt = currentOption();
    queueBtn.classList.toggle("is-active", mode === "queue");
    nowBtn.classList.toggle("is-active", mode === "now");
    if (opt?.kind === "session") {
      modeRow.hidden = !opt.running;
      const parts = [opt.hint, dispatchModeHint(opt.session, mode, t)].filter(Boolean);
      hintEl.textContent = parts.join(" · ");
      hintEl.hidden = !hintEl.textContent;
      setButtonText(activeStartBtn, t("dispatch.create_and_send"));
    } else {
      modeRow.hidden = true;
      hintEl.textContent = sessions.length ? "" : t("dispatch.no_sessions_hint");
      hintEl.hidden = !hintEl.textContent;
      setButtonText(activeStartBtn, targetValue === "none" ? t("action.create") : t("create.create_and_start_session"));
    }
    if (createBtn) createBtn.disabled = false;
  };

  const renderOptions = () => {
    options = dispatchTargetOptions(sessions, t);
    clear(targetSel);
    const sessionOpts = options.filter((o) => o.kind === "session");
    const otherOpts = options.filter((o) => o.kind !== "session");
    const makeOpt = (o) => {
      const text = o.hint ? `${o.label} — ${o.hint}` : o.label;
      return h("option", { value: o.value, selected: o.value === targetValue ? true : undefined }, text);
    };
    if (sessionOpts.length) {
      targetSel.appendChild(h("optgroup", { label: t("dispatch.existing_group") }, sessionOpts.map(makeOpt)));
      targetSel.appendChild(h("optgroup", { label: t("dispatch.new_group") }, otherOpts.map(makeOpt)));
    } else {
      for (const o of otherOpts) targetSel.appendChild(makeOpt(o));
    }
    if (!options.some((o) => o.value === targetValue)) targetValue = "new_dialog";
    targetSel.value = targetValue;
    syncUi();
  };

  const setMode = (next) => {
    mode = next === "now" ? "now" : "queue";
    syncUi();
  };

  targetSel.addEventListener("change", () => {
    userPicked = true;
    targetValue = targetSel.value;
    syncUi();
  });

  const fetchSessions = async () => {
    lastType = String(typeSel?.value || "");
    if (typeof api?.taskHandoffs !== "function") return;
    const seq = ++reqSeq;
    const branch = extractBranchTags();
    const q = String(titleInput?.value || "").trim();
    const params = {
      ...(branch.length ? { tags: branch.join(",") } : {}),
      ...(q ? { q } : {}),
      ...(typeSel?.value ? { type: typeSel.value } : {}),
      include_stopped: 1,
    };
    try {
      const data = await api.taskHandoffs(params);
      if (seq !== reqSeq) return;
      sessions = Array.isArray(data?.sessions) ? data.sessions : [];
      if (!userPicked) {
        const def = pickDefaultDispatchTarget(sessions);
        targetValue = def.kind === "session" ? `session:${def.id}` : def.kind;
      }
      renderOptions();
    } catch {
      if (seq !== reqSeq) return;
      sessions = [];
      if (!userPicked) targetValue = "new_dialog";
      renderOptions();
    }
  };

  const onTagsInput = () => {
    const nextKey = extractBranchTags().join(",");
    if (nextKey === lastBranchKey) return;
    lastBranchKey = nextKey;
    if (!visible) return;
    clearTimeout(tagTimer);
    tagTimer = setTimeout(() => { fetchSessions(); }, 250);
  };
  const onTypeChange = () => {
    const nextType = String(typeSel?.value || "");
    if (!visible || nextType === lastType || !QUICK_CREATE_TYPES.includes(nextType)) return;
    fetchSessions();
  };
  tagsInput?.addEventListener?.("input", onTagsInput);
  typeSel?.addEventListener?.("change", onTypeChange);
  renderOptions();

  const sync = (canDispatch, nextStartBtn = null) => {
    if (nextStartBtn) activeStartBtn = nextStartBtn;
    visible = Boolean(canDispatch);
    el.hidden = !visible;
    syncUi();
    const curType = String(typeSel?.value || "");
    if (visible && (!fetched || (curType !== lastType && QUICK_CREATE_TYPES.includes(curType)))) {
      fetched = true;
      lastBranchKey = extractBranchTags().join(",");
      fetchSessions();
    }
  };

  const dispatch = async ({ createPayload, onCreated, fallbackLaunch }) => {
    const target = parseTargetValue(targetValue);
    if (target.kind === "session" && typeof api?.taskHandoff === "function") {
      const opt = currentOption();
      const body = {
        create: createPayload,
        session: target.id,
        ...(opt?.running ? { mode } : {}),
      };
      const data = await api.taskHandoff(body);
      onCreated?.(data?.unit || null);
      ctx.toast?.(handoffToast(data?.handoff, t), "ok", {
        duration: 6000,
        action: { label: t("tasks.handoff.open"), onClick: () => revealDispatchedSession(ctx, target.id) },
      });
      await ctx.refresh?.();
      return { handled: true, uid: data?.unit?.uid || data?.handoff?.uid || "" };
    }
    const data = await api.createUnit(createPayload);
    onCreated?.(data.unit);
    ctx.toast?.(t("toast.created", { uid: data.unit.uid }), "ok");
    await ctx.refresh?.();
    if (target.kind === "none") {
      ctx.openUnit?.(data.unit.uid);
    } else if (target.kind === "new" && typeof ctx.startQuickSession === "function") {
      await ctx.startQuickSession({ ...data.unit, body: createPayload?.body || bodyInput?.value || "" });
    } else {
      fallbackLaunch?.(data.unit);
    }
    return { handled: true, uid: data.unit.uid };
  };

  return {
    el,
    sync,
    refresh: fetchSessions,
    getTarget: () => parseTargetValue(targetValue),
    getMode: () => mode,
    dispatch,
    destroy: () => {
      clearTimeout(tagTimer);
      tagsInput?.removeEventListener?.("input", onTagsInput);
      typeSel?.removeEventListener?.("change", onTypeChange);
    },
  };
}

/** Unit context-menu item to dispatch (or reassign) an idea/question/task/claim to an agent session. */
export function dispatchMenuItem(ctx, unit) {
  if (!ctx || ctx.crossProject || ctx.readOnly || isDemoProject(ctx.S?.project)) return null;
  if (typeof ctx.dispatchTaskSession !== "function") return null;
  const resolved = resolveUnitForDispatch(ctx, unit);
  if (!isDispatchableUnit(resolved)) return null;
  const reassign = isReassignDispatchUnit(resolved);
  return {
    id: "quick-dispatch",
    label: t(reassign ? "dispatch.reassign_menu_item" : "dispatch.menu_item"),
    icon: "send",
    onClick: () => ctx.dispatchTaskSession(resolved, null),
  };
}

/** Compact inspector top-bar button shown only for unclaimed waiting units (D-0786 Option A). */
export function inspectorDispatchBtn(ctx, unit, preview = false) {
  if (preview || !ctx || ctx.readOnly || isDemoProject(ctx.S?.project)) return null;
  if (typeof ctx.dispatchTaskSession !== "function" || !isPrimaryDispatchUnit(unit)) return null;
  return h("button", {
    class: "icon-btn qd-inspector-btn",
    type: "button",
    "data-inspector-dispatch": "1",
    title: t("dispatch.menu_item"),
    "aria-label": t("dispatch.menu_item"),
    "aria-haspopup": "menu",
    onclick: (e) => ctx.dispatchTaskSession(unit, e.currentTarget),
  }, icon("send", "sm"));
}

/** Topbar quick-dispatch button opening the quick idea capture + dispatch dialog. */
export function quickDispatchTopBtn(ctx, { compact = false } = {}) {
  if (!ctx || ctx.readOnly || isDemoProject(ctx.S?.project) || typeof ctx.openCreate !== "function") return null;
  return h("button", {
    class: compact ? "btn sm qd-top-btn" : "btn sm top-ctl qd-top-btn",
    type: "button",
    "data-quick-dispatch-btn": "1",
    title: t("dispatch.top_btn_title"),
    onclick: () => ctx.openCreate({ type: "idea", quick: true }),
  }, icon("send", "sm"), h("span", null, t("dispatch.top_btn")));
}
