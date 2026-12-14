// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The Editor's side views for the open document: Outline (Markdown headings,
// node body headings, or code symbols) and Timeline (Git commits for workspace
// files, or Node Text History revisions for ARK node tabs).
// views/editor.js owns the documents and passes a host:
//
//   host.doc()            the focused group's document (see editor.js docInfo)
//   host.ctx?.()          the app context (for node history modals & write permissions)
//   host.jump(index)      show outline item `index` in the editor
//   host.toggle(id)       fold / unfold one outline item
//   host.fold(action)     a folding command (shortcuts.js FOLD_ACTIONS ids)
//   host.openRev(path, entry, { pin })   that version, read-only
//   host.openDiff(path, entry)           that version against the current file
//
// Both repaint on EDITOR_DOC (fired by editor.js when the document, its text,
// its folds or the cursor position change).

import { h, clear, relativeTime, fmtDateTime } from "../dom.js";
import { t, localizeServer } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { toast } from "../components.js";
import { openContextMenu } from "../context-menu.js";
import { buildTree } from "../outline-model.js";
import {
  outlineEmptyKey, timelineTargetFor, classifyNodeHistoryMessage, classifyNodeHistoryActor,
  nodeTimelineState, createTimelineStore,
} from "../editor-node-panels-model.js";
import { openNodeHistory, NODE_HISTORY_CHANGED_EVENT } from "../node-history.js";
import { UNIT_SAVED_EVENT } from "../unit-edit.js";
import { canAssign } from "../assign-menu.js";
import { syncNodeHistoryToolbar } from "./node-outline-bridge.js";
import { selectNodeRevision, clearNodeRevision } from "./node-revision-view.js";

export const EDITOR_DOC = "ark:editor-doc";

const KIND_MARK = { function: "ƒ", method: "m", class: "C", type: "T", enum: "E" }; // i18n-ignore: symbol glyphs

// ------------------------------------------------------------------ outline
export function createOutlinePanel(host) {
  const list = h("div", { class: "ed-outline-list", role: "tree", "aria-label": t("workbench.view.outline") });
  const note = h("div", { class: "ed-panel-note" });
  const el = h("div", { class: "ed-outline", dataset: { panel: "outline" } }, note, list);
  let signature = "";
  let current = -1;
  let rows = [];          // visible rows in order: { node, el }
  let selected = -1;      // keyboard selection (index into rows)

  function paint() {
    const doc = host.doc();
    const next = doc ? `${doc.key}|${doc.version}|${doc.supported}|${doc.loading}|${[...doc.collapsed].join("\u0001")}` : "";
    if (next !== signature) {
      signature = next;
      rebuild(doc);
    }
    mark(doc ? doc.current : -1);
  }

  function rebuild(doc) {
    clear(list);
    rows = [];
    note.hidden = true;
    const emptyKey = outlineEmptyKey(doc);
    if (emptyKey) {
      note.textContent = t(emptyKey);
      note.hidden = false;
      return;
    }
    const walk = (nodes, depth) => {
      for (const node of nodes) {
        const open = !doc.collapsed.has(node.id);
        const hasKids = node.children.length > 0;
        const row = h("div", {
          class: "ed-outline-row", role: "treeitem", tabindex: "-1", title: node.item.text,
          "aria-level": String(depth + 1), "aria-expanded": hasKids ? String(open) : undefined,
          dataset: { index: String(node.index), line: String(node.item.line) },
          style: { paddingLeft: `${6 + depth * 12}px` },
        },
          h("button", {
            class: `ed-outline-twisty ${hasKids ? "" : "leaf"}`.trim(), type: "button", tabindex: "-1",
            "aria-label": t(open ? "editor.fold.fold_section" : "editor.fold.unfold_section"),
            onclick: (event) => { event.stopPropagation(); if (hasKids) host.toggle(node.id); },
          }, hasKids ? icon(open ? "chevron" : "chevronRight", "sm") : null),
          h("span", { class: `ed-outline-kind kind-${node.item.kind}` },
            node.item.kind === "heading" ? `H${node.item.level}` : KIND_MARK[node.item.kind] || "·"),
          h("span", { class: "name" }, node.item.text || t("editor.outline.untitled")),
          h("span", { class: "ln" }, String(node.item.line)));
        row.addEventListener("mousedown", (event) => { if (!event.target.closest(".ed-outline-twisty")) event.preventDefault(); });
        row.addEventListener("click", () => { select(rows.findIndex((item) => item.el === row)); host.jump(node.index); });
        list.appendChild(row);
        rows.push({ node, el: row });
        if (hasKids && open) walk(node.children, depth + 1);
      }
    };
    walk(buildTree(doc.items), 0);
    current = -2;
  }

  function mark(index) {
    if (index === current) return;
    current = index;
    let shown = null;
    for (const { node, el: row } of rows) {
      const on = node.index === index;
      row.classList.toggle("on", on);
      if (on) shown = row;
    }
    // Inside a folded section: mark the visible ancestor.
    if (!shown && index >= 0) {
      const before = rows.filter((row) => row.node.index < index).pop();
      if (before) { before.el.classList.add("on"); shown = before.el; }
    }
    if (shown && !el.contains(document.activeElement)) shown.scrollIntoView({ block: "nearest" });
  }

  function select(index) {
    if (!rows.length) return;
    selected = Math.max(0, Math.min(rows.length - 1, index));
    rows.forEach((row, i) => row.el.classList.toggle("sel", i === selected));
    rows[selected].el.focus({ preventScroll: true });
    rows[selected].el.scrollIntoView({ block: "nearest" });
  }

  list.addEventListener("keydown", (event) => {
    const row = rows[selected];
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      select(selected + (event.key === "ArrowDown" ? 1 : -1));
    } else if (event.key === "Home" || event.key === "End") {
      event.preventDefault();
      select(event.key === "Home" ? 0 : rows.length - 1);
    } else if (event.key === "Enter" && row) {
      event.preventDefault();
      host.jump(row.node.index);
    } else if ((event.key === "ArrowLeft" || event.key === "ArrowRight") && row?.node.children.length) {
      const open = !host.doc()?.collapsed.has(row.node.id);
      if (open === (event.key === "ArrowLeft")) {
        event.preventDefault();
        const index = row.node.index;
        host.toggle(row.node.id);
        requestAnimationFrame(() => select(rows.findIndex((item) => item.node.index === index)));
      }
    }
  });
  list.addEventListener("focusin", () => { if (selected < 0 && rows.length) select(Math.max(0, rows.findIndex((row) => row.el.classList.contains("on")))); });

  let frame = 0;
  const schedule = () => {
    if (frame) return;
    frame = requestAnimationFrame(() => { frame = 0; if (el.isConnected) paint(); });
  };
  window.addEventListener(EDITOR_DOC, schedule);
  return {
    el,
    shown: () => { signature = ""; paint(); },
    // The current section's line for "fold current" while the Outline has focus.
    focusedLine: () => (el.contains(document.activeElement) && rows[selected] ? rows[selected].node.item.line : 0),
  };
}

// ----------------------------------------------------------------- timeline
export function createTimelinePanel(host) {
  const list = h("div", { class: "ed-timeline-list", role: "list", "aria-label": t("workbench.view.timeline") });
  const note = h("div", { class: "ed-panel-note" });
  const el = h("div", { class: "ed-timeline", dataset: { panel: "timeline" } }, note, list);
  let painted = "";

  const store = createTimelineStore({
    loadFile: (target) => api.workspaceTimeline(target.path, 100),
    loadNode: (target) => api.nodeHistory(target.uid, { limit: 50, offset: 0 }, target.projectId || undefined),
    formatError: (err) => localizeServer(err.message) || err.message,
  });

  function loadTarget(target, { force = false } = {}) {
    store.load(target, {
      force,
      onStateChange: (changedKey, entry) => {
        if (target.kind === "node" && entry?.data) {
          syncNodeHistoryToolbar(target.uid, Boolean(entry.data.enabled));
        }
        // Only repaint when the currently focused editor tab still matches this key.
        if (el.isConnected && timelineTargetFor(host.doc()).cacheKey === changedKey) paint(true);
      },
    });
  }

  function formatNodeRevisionSubject(version) {
    const info = classifyNodeHistoryMessage(version?.message);
    if (info.labelKey) return { info, text: t(info.labelKey, info.params || {}) };
    return { info, text: info.raw || String(version?.id || "").slice(0, 8) };
  }

  function formatNodeActor(author) {
    const actor = classifyNodeHistoryActor(author);
    if (actor.kind === "agent") return `${t("editor.timeline.node_actor_agent")} ${actor.name}`;
    if (actor.kind === "human_ui") return t("editor.timeline.node_actor_ui");
    return actor.name || t("editor.timeline.node_actor_unknown");
  }

  function renderNodeRevisionRows(target, versions, head) {
    const viewRevInPlace = (version, { toggle = true } = {}) => {
      if (!target.tabKey) return;
      selectNodeRevision(target.tabKey, version, { uid: target.uid, projectId: target.projectId, toggle });
    };
    const openDiff = (version) => {
      openNodeHistory(target.unit, host.ctx?.() || null, { to: version.id, view: "diff" });
    };
    const isLive = !target.rev;
    const currentRow = h("div", {
      class: `ed-timeline-row is-current ${isLive ? "on" : ""}`.trim(), role: "listitem", tabindex: "0",
      "aria-current": isLive ? "true" : undefined,
      title: t("editor.timeline.node_current"),
      dataset: { nodeCurrent: "1" },
    },
      h("span", { class: "ed-timeline-dot kind-current", "aria-hidden": "true" }),
      h("div", { class: "ed-timeline-main" },
        h("div", { class: "subject" }, t("editor.timeline.node_current")),
        h("div", { class: "meta" }, t(target.dirty ? "editor.timeline.node_current_unsaved" : "editor.timeline.node_current_meta"))));
    currentRow.addEventListener("click", () => { if (target.tabKey) clearNodeRevision(target.tabKey); });
    currentRow.addEventListener("keydown", (event) => {
      if (event.key === "Enter") { event.preventDefault(); if (target.tabKey) clearNodeRevision(target.tabKey); }
      if (event.key === "ArrowDown") { event.preventDefault(); currentRow.nextElementSibling?.focus(); }
    });
    list.appendChild(currentRow);

    for (const version of versions) {
      const { info, text: subject } = formatNodeRevisionSubject(version);
      const actorText = formatNodeActor(version.author);
      const short = String(version.id || "").slice(0, 8);
      const dotCls = [
        "ed-timeline-dot",
        (info.kind === "checkpoint" || info.kind === "enable") ? "kind-checkpoint" : "",
        (info.kind === "restore" || info.kind === "apply") ? "kind-restore" : "",
      ].filter(Boolean).join(" ");
      const isHead = Boolean(head && version.id === head);
      const isActive = Boolean(target.rev && version.id === target.rev);
      const row = h("div", {
        class: `ed-timeline-row ${isHead ? "is-head" : ""} ${isActive ? "on" : ""}`.trim(), role: "listitem", tabindex: "0",
        "aria-current": isActive ? "true" : undefined,
        title: `${subject}\n${actorText} · ${fmtDateTime(version.created_at)}\n${short}`,
        dataset: { rev: version.id, nodeRev: version.id },
      },
        h("span", { class: dotCls, "aria-hidden": "true" }),
        h("div", { class: "ed-timeline-main" },
          h("div", { class: "subject" }, subject),
          h("div", { class: "meta" }, `${actorText} · ${relativeTime(version.created_at)}`,
            short ? h("span", { class: "renamed" }, ` · ${short}`) : null)),
        h("button", {
          class: "icon-btn ed-timeline-compare", type: "button",
          title: t("editor.timeline.node_open_diff"), "aria-label": t("editor.timeline.node_open_diff"),
          onclick: (event) => { event.stopPropagation(); openDiff(version); },
        }, icon("git", "sm")));
      row.addEventListener("click", () => viewRevInPlace(version, { toggle: true }));
      row.addEventListener("keydown", (event) => {
        if (event.key === "Enter") { event.preventDefault(); viewRevInPlace(version, { toggle: true }); }
        if (event.key === "ArrowDown") { event.preventDefault(); row.nextElementSibling?.focus(); }
        if (event.key === "ArrowUp") { event.preventDefault(); row.previousElementSibling?.focus(); }
      });
      row.addEventListener("contextmenu", (event) => {
        event.preventDefault();
        openContextMenu({ x: event.clientX, y: event.clientY, items: [
          { label: t("editor.timeline.node_view_version"), icon: "eye", onClick: () => viewRevInPlace(version, { toggle: false }) },
          { label: t("editor.timeline.node_open_diff"), icon: "git", onClick: () => openDiff(version) },
          { label: t("editor.timeline.copy_hash"), icon: "copy", onClick: () => navigator.clipboard?.writeText(version.id) },
        ] });
      });
      list.appendChild(row);
    }
  }

  function renderNodeTimeline(target, entry, say) {
    const view = nodeTimelineState(entry);
    if (view.status === "idle") { loadTarget(target); return; }
    if (view.status === "loading") { say(t("action.loading")); return; }
    if (view.status === "error") { say(view.error, "err"); return; }
    if (view.status === "unavailable") { say(t("history.git_required")); return; }
    syncNodeHistoryToolbar(target.uid, view.status === "ready" || view.status === "empty");

    if (view.status === "disabled") {
      clear(note);
      note.className = "ed-panel-note ed-timeline-disabled";
      note.appendChild(h("div", null, t("editor.timeline.node_disabled")));
      const ctx = host.ctx?.() || null;
      if (canAssign(ctx?.S)) {
        const enableBtn = h("button", {
          class: "btn sm ed-timeline-action", type: "button", dataset: { enableNodeHistory: target.uid },
          onclick: async () => {
            enableBtn.disabled = true;
            try {
              const updated = await api.setNodeHistory(target.uid, true, target.projectId || undefined);
              store.setData(target.cacheKey, updated);
              syncNodeHistoryToolbar(target.uid, true);
              window.dispatchEvent(new CustomEvent(NODE_HISTORY_CHANGED_EVENT, {
                detail: { uid: target.uid, project: target.projectId, data: updated },
              }));
              toast(t("editor.timeline.node_enabled_toast"), "ok");
              paint(true);
            } catch (err) {
              enableBtn.disabled = false;
              toast(localizeServer(err.message) || err.message, "err");
            }
          },
        }, icon("clock", "sm"), t("editor.timeline.enable_history"));
        note.appendChild(enableBtn);
      }
      note.hidden = false;
      if (view.versions.length) renderNodeRevisionRows(target, view.versions, view.head);
      return;
    }

    if (view.status === "empty") {
      say(t("editor.timeline.node_empty"));
      if (view.pending) list.appendChild(h("div", { class: "ed-timeline-banner" }, t("editor.timeline.node_pending")));
      return;
    }

    if (view.pending) list.appendChild(h("div", { class: "ed-timeline-banner" }, t("editor.timeline.node_pending")));
    renderNodeRevisionRows(target, view.versions, view.head);
    if (view.hasMore) {
      list.appendChild(h("button", {
        class: "btn sm ghost ed-timeline-more", type: "button",
        onclick: () => openNodeHistory(target.unit, host.ctx?.() || null),
      }, t("editor.timeline.node_more", { n: view.versions.length })));
    }
  }

  function renderFileTimeline(target, entry, say) {
    if (!entry) { loadTarget(target); return; }
    if (entry.loading) { say(t("action.loading")); return; }
    if (entry.error) { say(entry.error, "err"); return; }
    const data = entry.data || {};
    if (!data.is_repo) { say(t("editor.timeline.no_repo")); return; }
    const entries = data.entries || [];
    if (!entries.length) { say(t("editor.timeline.empty")); return; }
    const path = target.path;
    for (const item of entries) {
      const row = h("div", {
        class: `ed-timeline-row ${target.rev && item.rev.startsWith(target.rev) ? "on" : ""}`.trim(), role: "listitem", tabindex: "0",
        title: `${item.subject}\n${item.author} · ${fmtDateTime(item.time)}\n${item.short}${item.path !== path ? ` · ${item.path}` : ""}`,
        dataset: { rev: item.rev },
      },
        h("span", { class: "ed-timeline-dot", "aria-hidden": "true" }),
        h("div", { class: "ed-timeline-main" },
          h("div", { class: "subject" }, item.subject || item.short),
          h("div", { class: "meta" }, `${item.author} · ${relativeTime(item.time)}`,
            item.path !== path ? h("span", { class: "renamed" }, ` · ${item.path}`) : null)),
        h("button", {
          class: "icon-btn ed-timeline-compare", type: "button", title: t("editor.timeline.compare"), "aria-label": t("editor.timeline.compare"),
          disabled: item.inside === false ? true : undefined,
          onclick: (event) => { event.stopPropagation(); host.openDiff(path, item); },
        }, icon("git", "sm")));
      const open = (pin) => {
        if (item.inside === false) { toast(t("editor.timeline.outside"), "err"); return; }
        host.openRev(item.path, item, { pin });
      };
      row.addEventListener("click", () => open(false));
      row.addEventListener("dblclick", () => open(true));
      row.addEventListener("keydown", (event) => {
        if (event.key === "Enter") { event.preventDefault(); open(event.ctrlKey || event.metaKey); }
        if (event.key === "ArrowDown") { event.preventDefault(); row.nextElementSibling?.focus(); }
        if (event.key === "ArrowUp") { event.preventDefault(); row.previousElementSibling?.focus(); }
      });
      row.addEventListener("contextmenu", (event) => {
        event.preventDefault();
        openContextMenu({ x: event.clientX, y: event.clientY, items: [
          { label: t("editor.timeline.open_version"), icon: "file", onClick: () => open(true) },
          { label: t("editor.timeline.compare"), icon: "git", disabled: item.inside === false, onClick: () => host.openDiff(path, item) },
          { label: t("editor.timeline.copy_hash"), icon: "copy", onClick: () => navigator.clipboard?.writeText(item.rev) },
        ] });
      });
      list.appendChild(row);
    }
    if (data.truncated) list.appendChild(h("div", { class: "ed-panel-note" }, t("editor.timeline.truncated", { n: entries.length })));
  }

  function paint(force = false) {
    const doc = host.doc();
    const target = timelineTargetFor(doc);
    const entry = target.cacheKey ? store.get(target.cacheKey) : null;
    const signature = `${target.cacheKey}|${target.rev || ""}|${target.dirty ? "1" : "0"}|${entry?.seq || 0}|${entry?.loading ? "l" : ""}|${entry?.data ? "d" : ""}|${entry?.error || ""}`;
    if (!force && signature === painted) return;
    painted = signature;
    clear(list);
    clear(note);
    note.hidden = true;
    const say = (text, cls = "") => { note.textContent = text; note.className = `ed-panel-note ${cls}`.trim(); note.hidden = false; };
    if (target.kind === "none") { say(t("editor.timeline.no_file")); return; }
    if (target.kind === "node") { renderNodeTimeline(target, entry, say); return; }
    renderFileTimeline(target, entry, say);
  }

  let frame = 0;
  const schedule = () => {
    if (frame) return;
    frame = requestAnimationFrame(() => { frame = 0; if (el.isConnected) paint(); });
  };
  window.addEventListener(EDITOR_DOC, schedule);
  window.addEventListener(NODE_HISTORY_CHANGED_EVENT, (event) => {
    const { uid, project, data } = event.detail || {};
    if (!uid) return;
    const active = timelineTargetFor(host.doc());
    if (data && active.kind === "node" && active.uid === uid && (!project || !active.projectId || active.projectId === project)) {
      store.setData(active.cacheKey, data);
      syncNodeHistoryToolbar(uid, Boolean(data.enabled));
    } else {
      store.forgetNode(uid, project || "");
      if (data) syncNodeHistoryToolbar(uid, Boolean(data.enabled));
    }
    if (el.isConnected) paint(true);
  });
  window.addEventListener(UNIT_SAVED_EVENT, (event) => {
    const uid = event.detail?.unit?.uid;
    if (!uid) return;
    store.forgetNode(uid);
    const active = timelineTargetFor(host.doc());
    if (el.isConnected && active.kind === "node" && active.uid === uid) paint(true);
  });
  return {
    el,
    shown: () => paint(true),
    refresh: () => {
      const target = timelineTargetFor(host.doc());
      if (target.kind !== "none") loadTarget(target, { force: true });
    },
    // A saved file has new history once committed; drop what we know.
    forget: (path) => { store.forgetFile(path); paint(true); },
  };
}
