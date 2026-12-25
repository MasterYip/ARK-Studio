// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Shared right-click menu for ARK units shown as DOM rows/cards (lists,
// boards, outlines, Gantt rows, dashboards).  Any element carrying
// data-unit-ref="<uid>" gets the menu through one delegated listener; the
// canvas graph builds its own richer menu and adds the same "Open in Editor"
// entry (see graph.js _openGraphContextMenu).

import { t } from "./i18n.js";
import { copyText } from "./dom.js";
import { openContextMenu } from "./context-menu.js";
import { assignMenuItem, setAssignContext } from "./assign-menu.js";
import { installUnitReferences } from "./unit-references.js";
import { exportBundleMenuItem } from "./export-menu.js";
import { historyMenuItem, setHistoryContext } from "./node-history.js";
import { setNodeReveal } from "./node-reveal.js";
import { agentMessageMenuItem } from "./agent-messages.js";
import { installMovePlanLinks, projectSplitMenuItem } from "./project-move.js";
import { isLocateShortcut, locateInMapItem, locateUnit } from "./locate-map.js";
import { pluginUnitMenuItems } from "./plugin-host.js";
import { autoResearchMenuItem } from "./auto-research-ui.js";
import { dispatchMenuItem } from "./quick-dispatch.js";
import { unitShareMenuItem } from "./unit-share-ui.js";
import { filterUnitMenuItems, simpleModeActive } from "./simple-mode-ui.js";

export const OPEN_IN_EDITOR_SHORTCUT = "Alt+Enter";

export function unitEditorSource(unit) {
  const uid = String(unit?.uid || unit?.id || "");
  // Without a known title the Editor keeps the tab's current one (or the uid).
  return unit?.title ? { kind: "unit", uid, title: unit.title } : { kind: "unit", uid };
}

// `reveal` ({ field, line, commentId }) scrolls the node tab to a match.
export function openUnitInEditor(ctx, unit, { preview = false, reveal = null } = {}) {
  const source = unitEditorSource(unit);
  if (!source.uid || !ctx?.openInEditor) return false;
  setNodeReveal(source.uid, reveal);
  ctx.openInEditor(source, { preview });
  return true;
}

// The "Open in Editor" entry, shared by every unit menu.
export function openInEditorItem(ctx, unit) {
  return {
    label: t("editor.open_in_editor"), icon: "edit", shortcut: OPEN_IN_EDITOR_SHORTCUT,
    onClick: () => openUnitInEditor(ctx, unit),
  };
}

function cardProjectOf(el) {
  const host = el?.closest?.("[data-project], [data-hc-project]");
  return host?.dataset?.project || host?.dataset?.hcProject || "";
}

function crossProjectCtx(ctx, projectId) {
  const proj = (ctx.S?.projects || []).find((p) => p.id === projectId);
  const name = proj?.name || projectId;
  const enc = encodeURIComponent;
  const openEditorHash = (uid) => `#/editor/${enc(`unit:${uid}`)}`;
  // The override is a rank only (the project list carries no
  // project_capabilities): drop the open project's capabilities instead of
  // reusing them for a different project (T-0571).
  const session = proj?.permission
    ? { ...(ctx.S?.session || {}), project_permission: proj.permission, project_capabilities: null }
    : { ...(ctx.S?.session || {}) };
  return {
    ...ctx,
    crossProject: true,
    S: { ...(ctx.S || {}), project: { id: projectId, name }, session, units: [], detail: null },
    openUnit: (uid) => ctx.switchProject?.({ id: projectId, name }, { targetHash: openEditorHash(uid) }),
    openInEditor: (source) => (source?.uid
      ? ctx.switchProject?.({ id: projectId, name }, { targetHash: openEditorHash(source.uid) })
      : null),
    locateInMap: (uid) => ctx.switchProject?.({ id: projectId, name }, { afterOpen: () => ctx.locateInMap?.(uid) }),
    refresh: () => ctx.refreshMyBoard?.(true),
    unitsChanged: () => ctx.refreshMyBoard?.(true),
  };
}

function contextForRow(ctx, row) {
  const cardProject = cardProjectOf(row);
  if (cardProject && cardProject !== ctx.S?.project?.id) return crossProjectCtx(ctx, cardProject);
  return ctx;
}

export function unitMenuItems(ctx, unit, event = null) {
  const uid = String(unit?.uid || unit?.id || "");
  if (unit?.reviewGroup) {
    return [
      locateInMapItem(unit, ctx),
      { label: t("unit_menu.copy_uid"), icon: "copy", onClick: () => copyText(uid) },
    ];
  }
  const project = ctx?.S?.project?.id || "";
  const pluginItems = pluginUnitMenuItems(unit);
  return filterUnitMenuItems([
    {
      id: "open-details", label: t("unit_menu.open_details"), icon: "search",
      onClick: () => ctx.openUnit?.(uid, event ? { x: event.clientX, y: event.clientY } : null, { revealPane: true }),
    },
    openInEditorItem(ctx, unit),
    locateInMapItem(unit, ctx),
    historyMenuItem(unit, ctx),
    { separator: true },
    assignMenuItem([unit], ctx),
    dispatchMenuItem(ctx, unit),
    autoResearchMenuItem(ctx, unit),
    agentMessageMenuItem(ctx, unit), // experimental, null while off
    exportBundleMenuItem([{ uid }], undefined, { project }),
    ctx?.crossProject ? null : unitShareMenuItem(ctx, unit),
    ctx?.crossProject ? null : projectSplitMenuItem(ctx, unit),
    { label: t("unit_menu.copy_uid"), icon: "copy", onClick: () => copyText(uid) },
    ...(pluginItems.length ? [{ separator: true }, ...pluginItems] : []),
  ], simpleModeActive(ctx));
}

let installed = false;

export function installUnitContextMenu(ctx) {
  if (installed) return;
  installed = true;
  setAssignContext(ctx);
  setHistoryContext(ctx);
  installUnitReferences(ctx);
  installMovePlanLinks(ctx);
  document.addEventListener("contextmenu", (event) => {
    const target = event.target instanceof Element ? event.target : null;
    if (!target || target.closest("input, textarea, select, [contenteditable='true']")) return;
    const row = target.closest("[data-unit-ref]");
    const uid = row?.dataset.unitRef;
    if (!uid) return;
    event.preventDefault();
    const menuCtx = contextForRow(ctx, row);
    // A row may add its own items first (Needs you: Mark as read / unread).
    const extras = typeof row.menuExtras === "function" ? row.menuExtras() : [];
    openContextMenu({ x: event.clientX, y: event.clientY,
      items: [...extras, ...(extras.length ? [{ separator: true }] : []), ...unitMenuItems(menuCtx, rowUnit(row), event)] });
  });
  // Phones: a long press on a row or card raises the same menu.
  installLongPress();
  // Double-click a card/row opens the node as a pinned Editor tab; Alt+Enter
  // does the same for a focused row.
  document.addEventListener("dblclick", (event) => {
    const target = event.target instanceof Element ? event.target : null;
    if (!target || target.closest("button, a, input, textarea, select")) return;
    const row = target.closest("[data-unit-ref]");
    if (!row?.dataset.unitRef || row.dataset.reviewGroup) return;
    openUnitInEditor(contextForRow(ctx, row), { uid: row.dataset.unitRef });
  });
  // Alt+M (Settings › Shortcuts): locate the focused row's node, else the
  // node open in the inspector, in the research map.  Canvas graphs and the
  // command palette handle the key themselves.
  const activeDrawerUnit = (el) => {
    const drawer = el?.closest?.(".drawer[data-unit-uid]");
    const uid = drawer?.dataset.unitUid || "";
    if (uid) return { uid, title: ctx.S?.detail?.uid === uid ? ctx.S.detail.title : "" };
    return ctx.S?.drawerOpen && ctx.S.detail?.uid ? ctx.S.detail : null;
  };
  document.addEventListener("keydown", (event) => {
    if (event.defaultPrevented || !isLocateShortcut(event)) return;
    const target = event.target instanceof Element ? event.target : null;
    if (target?.closest("input, textarea, select, [contenteditable='true'], .graph-focusable")) return;
    const active = document.activeElement instanceof Element ? document.activeElement : target;
    const row = active?.closest?.("[data-unit-ref]");
    if (row?.dataset.reviewGroup) return;
    const unit = row ? rowUnit(row) : activeDrawerUnit(active);
    const locateCtx = row ? contextForRow(ctx, row) : ctx;
    if (unit && locateUnit(unit, locateCtx)) event.preventDefault();
  });
  document.addEventListener("keydown", (event) => {
    if (event.defaultPrevented || event.key !== "Enter" || !event.altKey || event.ctrlKey || event.metaKey) return;
    const target = event.target instanceof Element ? event.target : null;
    if (target?.closest("input, textarea, select, [contenteditable='true'], .graph-focusable")) return;
    const active = document.activeElement instanceof Element ? document.activeElement : target;
    const row = active?.closest?.("[data-unit-ref]");
    if (row?.dataset.unitRef && !row.dataset.reviewGroup) {
      event.preventDefault();
      openUnitInEditor(contextForRow(ctx, row), { uid: row.dataset.unitRef });
      return;
    }
    const unit = activeDrawerUnit(active);
    if (unit?.uid && openUnitInEditor(ctx, unit)) event.preventDefault();
  });
}

// What a [data-unit-ref] element says about its node: a review group card
// (data-review-group) is not a unit.
function rowUnit(row) {
  const uid = row.dataset.unitRef;
  const title = row.querySelector(".card-title, .t, h3")?.textContent?.trim() || "";
  return { uid, title, ...(row.dataset.reviewGroup ? { reviewGroup: row.dataset.reviewGroup } : {}) };
}

// A touch long press (500 ms without moving) on a unit row raises its menu;
// the browser's own long-press menu and the tap that ends the press are not
// doubled (as session-touch.js does for one element).
function installLongPress() {
  const LONG_PRESS_MS = 500;
  let timer = 0, start = null, fired = 0;   // fired 0: no long press yet, clicks are not swallowed
  const cancel = () => { clearTimeout(timer); timer = 0; start = null; };
  document.addEventListener("pointerdown", (event) => {
    cancel();
    if (event.pointerType === "mouse") return;
    const target = event.target instanceof Element ? event.target : null;
    const row = target?.closest("[data-unit-ref]");
    if (!row || target.closest("input, textarea, select, [contenteditable='true'], canvas")) return;
    start = { x: event.clientX, y: event.clientY };
    timer = setTimeout(() => {
      timer = 0;
      fired = performance.now();
      row.dispatchEvent(new MouseEvent("contextmenu", { clientX: start.x, clientY: start.y, bubbles: true, cancelable: true }));
    }, LONG_PRESS_MS);
  }, true);
  document.addEventListener("pointermove", (event) => {
    if (start && Math.hypot(event.clientX - start.x, event.clientY - start.y) > 10) cancel();
  }, true);
  for (const type of ["pointerup", "pointercancel"]) document.addEventListener(type, () => { clearTimeout(timer); timer = 0; }, true);
  document.addEventListener("contextmenu", (event) => {
    if (event.isTrusted && fired && performance.now() - fired < 800) { event.preventDefault(); event.stopImmediatePropagation(); }
  }, true);
  document.addEventListener("click", (event) => {
    // Only the tap that ends the press: the menu it opened stays usable.
    if (event.target instanceof Element && event.target.closest(".graph-menu")) return;
    if (fired && performance.now() - fired < 800) { event.preventDefault(); event.stopImmediatePropagation(); }
  }, true);
}
