// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// In-place historical revision viewing for ARK node tabs in the Editor:
// race-guarded snapshot loading, Historical Version Banner (back to current,
// compare diff, restore), and read-only snapshot protection that keeps any
// unsaved live draft intact.

import { h, fmtDateTime } from "../dom.js";
import { t, localizeServer } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { confirmDialog, toast } from "../components.js";
import { canAssign } from "../assign-menu.js";
import { openNodeHistory, NODE_HISTORY_CHANGED_EVENT } from "../node-history.js";
import { announceUnitSaved, syncUnitLocally, UNIT_RESTORE_CHECK_EVENT } from "../unit-edit.js";
import { classifyNodeHistoryActor, createNodeRevisionController } from "../editor-node-panels-model.js";
import { getNodeState, repaintNodeState, isNodeHistoryEnabled } from "./node-outline-bridge.js";

const controller = createNodeRevisionController({
  loadRevision: ({ uid, revision, projectId }) => api.nodeRevision(uid, revision, projectId || undefined),
  formatError: (err) => localizeServer(err.message) || err.message || String(err),
});

function formatActor(author) {
  const actor = classifyNodeHistoryActor(author);
  if (actor.kind === "agent") return `${t("editor.timeline.node_actor_agent")} ${actor.name}`;
  if (actor.kind === "human_ui") return t("editor.timeline.node_actor_ui");
  return actor.name || t("editor.timeline.node_actor_unknown");
}

function syncState(tabKey, revState, { repaint = true } = {}) {
  const state = getNodeState(tabKey);
  if (!state) return;
  state.viewingRev = revState || null;
  if (repaint) repaintNodeState(tabKey);
}

/** Switch a node tab in-place to display a historical revision (or toggle back to current). */
export function selectNodeRevision(tabKey, version, { uid, projectId = "", toggle = true } = {}) {
  const state = getNodeState(tabKey);
  if (!state) return Promise.resolve({ stale: false, state: null, cleared: false });
  const targetUid = uid || state.unit?.uid || state.uid;
  const targetProject = projectId || state.projectId || "";
  return controller.select(tabKey, version, {
    uid: targetUid,
    projectId: targetProject,
    toggle,
    onChange: (key, next) => syncState(key, next, { repaint: true }),
  });
}

/** Exit historical revision snapshot mode and restore the live editable node. */
export function clearNodeRevision(tabKey, { silent = false } = {}) {
  const cleared = controller.clear(tabKey);
  const state = getNodeState(tabKey);
  const hadOnState = Boolean(state?.viewingRev);
  if (state) state.viewingRev = null;
  if (!silent && (cleared || hadOnState)) repaintNodeState(tabKey);
  return cleared || hadOnState;
}

/** Clean up revision state when a node tab is closed. */
export function dropNodeRevision(tabKey) {
  controller.drop(tabKey);
}

/** Resolve the title, body, and vizScope to render for a node tab. */
export function snapshotDisplay(state) {
  const revView = state?.viewingRev || null;
  const isSnapshot = Boolean(revView);
  const ready = revView?.status === "ready";
  const draft = state.draft;
  return {
    revView,
    isSnapshot,
    title: ready ? revView.title : draft.title,
    body: ready ? revView.body : draft.body,
    vizScope: revView ? `${state.key}:rev:${revView.id}` : state.key,
  };
}

async function performInlineRestore(state, revView, ctx, button) {
  const unit = state.unit;
  const uid = unit?.uid || state.uid;
  const project = state.projectId || ctx?.S?.project?.id || "";
  const guard = new CustomEvent(UNIT_RESTORE_CHECK_EVENT, {
    cancelable: true,
    detail: { id: unit?.id, uid, project },
  });
  if (!window.dispatchEvent(guard)) {
    toast(t("history.unsaved"), "err");
    return;
  }
  const confirmed = await confirmDialog(t("history.confirm"), { confirmLabel: t("history.restore") });
  if (!confirmed) return;
  if (button) button.disabled = true;
  try {
    const hist = await api.nodeHistory(uid, { limit: 1, offset: 0 }, project || undefined);
    if (!hist?.enabled) {
      toast(t("editor.node_rev.history_disabled"), "err");
      if (button) button.disabled = false;
      return;
    }
    const data = await api.restoreNodeRevision(uid, {
      revision: revView.id,
      expected_hash: hist.current_hash,
    }, project || undefined);
    clearNodeRevision(state.key, { silent: true });
    if (data?.unit) {
      syncUnitLocally(ctx, data.unit);
      announceUnitSaved(data.unit, "history");
    }
    window.dispatchEvent(new CustomEvent(NODE_HISTORY_CHANGED_EVENT, {
      detail: { uid, project, data: null },
    }));
    toast(t("history.restored"), "ok");
    repaintNodeState(state.key);
  } catch (err) {
    if (button) button.disabled = false;
    toast(localizeServer(err.message) || err.message || String(err), "err");
  }
}

/** Render node-level banners (historical revision snapshot banner or live edit conflict banner). */
export function renderNodeBanners(main, state, ctx, resolveConflict) {
  const revView = state.viewingRev;
  if (revView) {
    const short = String(revView.id || "").slice(0, 8);
    const meta = revView.meta || {};
    const backBtn = h("button", {
      class: "btn sm primary", type: "button", dataset: { nodeRevBack: "1" },
      onclick: () => clearNodeRevision(state.key),
    }, icon("arrowLeft", "sm"), t("editor.node_rev.back_to_current"));

    if (revView.status === "loading") {
      main.appendChild(h("div", { class: "ed-banners" },
        h("div", { class: "ed-banner nd-rev-banner is-loading", dataset: { nodeRevBanner: revView.id, status: "loading" } },
          h("span", { class: "spinner" }),
          h("span", { class: "nd-rev-banner-text" }, t("editor.node_rev.loading", { rev: short })),
          h("div", { class: "nd-rev-banner-actions" }, backBtn))));
      return;
    }

    if (revView.status === "error") {
      main.appendChild(h("div", { class: "ed-banners" },
        h("div", { class: "ed-banner warn nd-rev-banner is-error", dataset: { nodeRevBanner: revView.id, status: "error" } },
          icon("alert", "sm"),
          h("span", { class: "nd-rev-banner-text" }, t("editor.node_rev.load_failed", { error: revView.error || "" })),
          h("div", { class: "nd-rev-banner-actions" }, backBtn))));
      return;
    }

    const uid = state.unit?.uid || state.uid;
    const compareBtn = h("button", {
      class: "btn sm", type: "button", dataset: { nodeRevDiff: revView.id },
      onclick: () => openNodeHistory(state.unit, ctx, { to: revView.id, view: "diff" }),
    }, icon("git", "sm"), t("editor.node_rev.compare_diff"));
    const writable = canAssign(ctx?.S) && isNodeHistoryEnabled(uid) !== false;
    const restoreBtn = writable ? h("button", {
      class: "btn sm ghost", type: "button", dataset: { nodeRevRestore: revView.id },
      onclick: () => performInlineRestore(state, revView, ctx, restoreBtn),
    }, icon("refresh", "sm"), t("editor.node_rev.restore")) : null;
    const summary = t("editor.node_rev.viewing", {
      rev: short,
      time: fmtDateTime(meta.created_at),
      actor: formatActor(meta.author),
    });
    main.appendChild(h("div", { class: "ed-banners" },
      h("div", { class: "ed-banner nd-rev-banner", dataset: { nodeRevBanner: revView.id, status: "ready" } },
        icon("clock", "sm"),
        h("span", { class: "nd-rev-banner-text", title: summary }, summary),
        h("div", { class: "nd-rev-banner-actions" }, compareBtn, restoreBtn, backBtn))));
    return;
  }

  if (state.conflict) {
    main.appendChild(h("div", { class: "ed-banners" }, h("div", { class: "ed-banner warn nd-conflict" },
      icon("alert", "sm"), t("node.conflict"),
      h("button", { class: "btn sm", type: "button", onclick: () => resolveConflict(state, "reload") }, t("node.reload")),
      h("button", { class: "btn sm danger", type: "button", onclick: () => resolveConflict(state, "overwrite") }, t("node.overwrite")))));
  }
}

/** Put a rendered node editor view into read-only snapshot mode while preserving live state.draft. */
export function applySnapshotReadOnly({ page, header, title, source, saveBtn, saveState, revView }) {
  page.classList.add("is-rev-snapshot");
  if (revView?.status === "loading") page.classList.add("is-rev-loading");
  title.readOnly = true;
  source.readOnly = true;
  if (header) {
    for (const ctrl of header.querySelectorAll("select, input, button")) {
      ctrl.disabled = true;
    }
  }
  saveBtn.hidden = true;
  saveBtn.disabled = true;
  saveState.textContent = t("editor.node_rev.readonly_badge");
  saveState.classList.add("is-readonly");
  saveState.classList.remove("pending");
}
