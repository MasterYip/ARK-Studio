// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Interactive XMind (.xmind) previewer & Phase 2 controlled editor (T-1177 / T-1184 / D-0998).
//
// Reuses ARK's native mind-map layout engine (`mindLayout` from `./mind-layout.js`)
// and renders normalized JSON from `GET /api/media/{id}/xmind` with pure DOM/SVG
// nodes (never innerHTML). Defaults to safe read-only preview; Edit mode applies
// Mind/XMind keyboard & drag-and-drop operations locally with undo/redo and saves
// conditionally via `POST /api/media/{id}/xmind/patch` with `expected_sha256`.

import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { saveDownload, saveDownloadAs } from "./download-link.js";
import { mindLayout } from "./mind-layout.js";
import { isSameOriginRawMediaUrl } from "./pdf-preview.js";
import {
  createXmindEditorModel,
  findTopicLocation,
  isDescendantTopic,
  normalizeSafeHttpUrl,
} from "./xmind-editor-model.js";
import { buildEditDetailPane, buildReadonlyDetailPane, xmindErrorMessage } from "./xmind-detail-ui.js";

const RAW_MEDIA_ID_RE = /\/api\/media\/(\d+)\/raw(?:[?#].*)?$/i;
const XMIND_EXT_RE = /\.xmind(?:[?#].*)?$/i;
const MIN_ZOOM = 0.35;
const MAX_ZOOM = 2.0;

/** Reports whether a lightbox item points to an .xmind archive. */
export function isXmindItem(item = {}, src = "") {
  const candidates = [item?.filename, item?.sourceUrl, item?.source_url, item?.url, item?.raw_url, src];
  return candidates.some((raw) => XMIND_EXT_RE.test(String(raw || "").trim()));
}

/** Extracts numeric media id from a same-origin `/api/media/{id}/raw` URL. */
export function mediaIdFromRawUrl(src) {
  if (!isSameOriginRawMediaUrl(src)) return "";
  const m = RAW_MEDIA_ID_RE.exec(String(src || "").trim());
  return m ? m[1] : "";
}

function safeHref(raw) {
  const s = normalizeSafeHttpUrl(raw);
  return s || "";
}

/**
 * Flattens one normalized XMind sheet into `{ nodes, edges, metaById, childCountById }`
 * compatible with `mindLayout(nodes, edges, ...)`.
 */
export function flattenSheetForMindLayout(sheet = {}, { includeFloating = true } = {}) {
  const nodes = [];
  const edges = [];
  const metaById = new Map();
  const childCountById = new Map();
  const seen = new Set();
  let order = 0;

  const visit = (topic, depth, parentId, isFloating = false) => {
    if (!topic || typeof topic !== "object") return;
    let id = String(topic.id || "").trim() || `t-${order}`;
    if (seen.has(id)) id = `${id}-${order}`;
    seen.add(id);
    order += 1;
    const title = String(topic.title || "").trim() || t("media.xmind.untitled_topic");
    const children = Array.isArray(topic.children) ? topic.children : [];
    nodes.push({
      id,
      title,
      type: depth === 0 ? "topic" : isFloating ? "idea" : "task",
      order,
      tags: [`seq:${order}`],
      x: 0,
      y: 0,
      w: 0,
      h: 0,
      status: "",
      importance: "",
      mindDepth: depth,
      isFloating,
    });
    metaById.set(id, {
      id,
      title,
      rawTitle: String(topic.title || ""),
      depth,
      isRoot: depth === 0 && !isFloating,
      isFloating,
      parentId,
      notes: String(topic.notes || ""),
      labels: Array.isArray(topic.labels) ? topic.labels.map(String) : [],
      markers: Array.isArray(topic.markers) ? topic.markers.map(String) : [],
      href: safeHref(topic.href),
      folded: Boolean(topic.folded),
      summaryCount: Number(topic.summary_count) || 0,
      boundaryCount: Number(topic.boundary_count) || 0,
      hasImage: Boolean(topic.has_image),
      childCount: children.length,
    });
    childCountById.set(id, children.length);
    if (parentId) edges.push({ id: `e-${edges.length}`, source: id, target: parentId, relation: "part_of" });
    for (const child of children) visit(child, depth + 1, id, isFloating);
  };

  if (sheet?.root_topic) visit(sheet.root_topic, 0, "", false);
  if (includeFloating && Array.isArray(sheet?.floating_topics)) {
    for (const ft of sheet.floating_topics) visit(ft, 0, "", true);
  }
  return { nodes, edges, metaById, childCountById };
}

/** Flattens a sheet into indented outline rows for accessible list fallback. */
export function outlineRows(sheet = {}) {
  const rows = [];
  const visit = (topic, depth, isFloating = false) => {
    if (!topic || typeof topic !== "object") return;
    const title = String(topic.title || "").trim() || t("media.xmind.untitled_topic");
    rows.push({
      id: String(topic.id || `row-${rows.length}`),
      depth,
      isRoot: depth === 0 && !isFloating,
      isFloating,
      title,
      rawTitle: String(topic.title || ""),
      notes: String(topic.notes || ""),
      labels: Array.isArray(topic.labels) ? topic.labels.map(String) : [],
      markers: Array.isArray(topic.markers) ? topic.markers.map(String) : [],
      href: safeHref(topic.href),
      folded: Boolean(topic.folded),
    });
    if (Array.isArray(topic.children)) {
      for (const ch of topic.children) visit(ch, depth + 1, isFloating);
    }
  };
  if (sheet?.root_topic) visit(sheet.root_topic, 0, false);
  if (Array.isArray(sheet?.floating_topics)) {
    for (const ft of sheet.floating_topics) visit(ft, 0, true);
  }
  return rows;
}

function warningLabel(code) {
  const key = `media.xmind.warn.${code}`;
  const text = t(key);
  return text === key ? code : text;
}

function svgEl(tag, attrs = {}) {
  const el = document.createElementNS("http://www.w3.org/2000/svg", tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v !== undefined && v !== null && v !== "") el.setAttribute(k, String(v));
  }
  return el;
}

function collectVisibleIds(sheet, collapsed) {
  const visible = new Set();
  const walk = (topic) => {
    if (!topic || typeof topic !== "object") return;
    const id = String(topic.id || "").trim();
    if (id) visible.add(id);
    if (id && collapsed.has(id)) return;
    if (Array.isArray(topic.children)) for (const ch of topic.children) walk(ch);
  };
  if (sheet?.root_topic) walk(sheet.root_topic);
  if (Array.isArray(sheet?.floating_topics)) for (const ft of sheet.floating_topics) walk(ft);
  return visible;
}

function countSheetTopics(sheet) {
  let count = 0;
  const walk = (node) => {
    if (!node || typeof node !== "object") return;
    count += 1;
    if (Array.isArray(node.children)) for (const ch of node.children) walk(ch);
  };
  if (sheet?.root_topic) walk(sheet.root_topic);
  if (Array.isArray(sheet?.floating_topics)) for (const ft of sheet.floating_topics) walk(ft);
  return count;
}

function isEditableTarget(el) {
  const tag = String(el?.tagName || "").toUpperCase();
  return tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || Boolean(el?.isContentEditable);
}

/**
 * Renders an XMind preview/editor workbench inside the shared media lightbox stage.
 */
export function renderXmindLightboxStage({ stage, src, item = {}, label = "", filename = "", isStale, setAbort } = {}) {
  const renderFallback = (hint) => {
    stage.dataset.kind = "file";
    stage.replaceChildren(
      h("div", { class: "iv-file iv-xmind-fallback" },
        h("span", { class: "iv-file-ext is-ext-doc" }, "XMIND"), // i18n-ignore: uppercase file-type badge code
        h("div", { class: "iv-file-name" }, label || filename),
        hint ? h("p", { class: "iv-xmind-fallback-hint" }, hint) : null,
        h("div", { class: "iv-file-actions" },
          src ? h("button", { class: "btn primary sm", type: "button", onclick: () => saveDownload(src, { filename }) }, icon("download", "sm"), t("action.download")) : null,
          src ? h("button", { class: "btn sm ghost", type: "button", onclick: () => saveDownloadAs(src, { filename }) }, icon("save", "sm"), t("download.save_as")) : null)),
    );
  };

  const mediaId = String(item?.id || item?.media_id || "").trim() || mediaIdFromRawUrl(src);
  if (!mediaId || typeof fetch !== "function") {
    renderFallback(t("media.xmind.no_projection"));
    return;
  }

  stage.dataset.kind = "xmind";
  stage.replaceChildren(
    h("div", { class: "iv-doc-loading", role: "status" }, h("span", { class: "spinner" }), t("media.xmind.loading")),
  );

  const controller = typeof AbortController === "function" ? new AbortController() : null;
  setAbort?.(controller);
  let project = String(item?.projectId || item?.project_id || "").trim();
  if (!project && src) {
    try {
      const parsed = new URL(src, typeof location !== "undefined" ? location.href : "http://localhost");
      project = String(parsed.searchParams.get("ark_project") || "").trim();
    } catch { /* ignore */ }
  }
  const query = project ? `?ark_project=${encodeURIComponent(project)}` : "";
  const url = `/api/media/${encodeURIComponent(mediaId)}/xmind${query}`;
  const reqHeaders = project ? { "X-ARK-Project": project } : {};

  fetch(url, { credentials: "same-origin", headers: reqHeaders, signal: controller?.signal })
    .then(async (res) => {
      if (isStale?.()) return;
      const payload = await res.json().catch(() => null);
      if (isStale?.()) return;
      if (!res.ok || !payload?.ok || !payload?.workbook?.sheets?.length) {
        renderFallback(payload?.error?.message || t("media.xmind.load_failed"));
        return;
      }
      setAbort?.(null);
      mountXmindWorkbench(stage, payload.workbook, {
        mediaId,
        project,
        revision: payload.revision || payload.workbook?.revision || "",
        isStale,
      });
    })
    .catch((err) => {
      if (isStale?.() || err?.name === "AbortError") return;
      setAbort?.(null);
      renderFallback(t("media.xmind.load_failed"));
    });
}

function mountXmindWorkbench(stage, initialWorkbook, ctx = {}) {
  const model = createXmindEditorModel(initialWorkbook, ctx.revision);
  const projectQuery = ctx.project ? `?ark_project=${encodeURIComponent(ctx.project)}` : "";
  const baseHeaders = ctx.project ? { "X-ARK-Project": ctx.project } : {};

  let sheetIdx = 0;
  let viewMode = "map"; // "map" | "outline"
  let editMode = false;
  let selectedId = "";
  let editingId = "";
  let dragTopicId = "";
  let saving = false;
  let statusText = "";
  let statusKind = ""; // "" | "ok" | "error" | "conflict"
  let zoom = 1;
  let panX = 28;
  let panY = 28;
  let activeInlineInput = null;
  const collapsedBySheet = new Map();

  const currentSheets = () => model.getWorkbook().sheets || [];
  const currentSheet = () => {
    const sheets = currentSheets();
    if (sheetIdx >= sheets.length) sheetIdx = 0;
    return sheets[sheetIdx] || sheets[0];
  };
  const currentSheetId = () => String(currentSheet()?.id || "");

  const getCollapsed = (idx) => {
    if (!collapsedBySheet.has(idx)) {
      const set = new Set();
      const visit = (topic) => {
        if (!topic || typeof topic !== "object") return;
        if (topic.folded && topic.id) set.add(String(topic.id));
        if (Array.isArray(topic.children)) for (const ch of topic.children) visit(ch);
      };
      const sh = currentSheets()[idx];
      if (sh?.root_topic) visit(sh.root_topic);
      collapsedBySheet.set(idx, set);
    }
    return collapsedBySheet.get(idx);
  };

  const setNotice = (kind, msg) => {
    statusKind = kind;
    statusText = msg;
  };

  const applyOp = (op, { nextSelectId = "", startRename = false } = {}) => {
    const res = model.apply(op);
    if (!res.ok) {
      setNotice("error", xmindErrorMessage(res.error));
      render();
      return null;
    }
    setNotice("", "");
    if (nextSelectId) selectedId = nextSelectId;
    else if (res.createdId) selectedId = res.createdId;
    if (startRename && res.createdId) editingId = res.createdId;
    render();
    return res;
  };

  const addChild = (parentId) => {
    const pid = parentId || selectedId;
    if (!pid) return;
    getCollapsed(sheetIdx).delete(pid);
    applyOp(
      { op: "add_topic", sheet_id: currentSheetId(), parent_id: pid, title: t("media.xmind.edit.new_topic") },
      { startRename: true },
    );
  };

  const addSibling = (topicId) => {
    const tid = topicId || selectedId;
    const sheet = currentSheet();
    const loc = findTopicLocation(sheet, tid);
    if (!loc) return;
    if (loc.isRoot || !loc.parent) {
      addChild(tid);
      return;
    }
    const parentId = String(loc.parent.id || "");
    if (!parentId) return;
    getCollapsed(sheetIdx).delete(parentId);
    applyOp(
      { op: "add_topic", sheet_id: currentSheetId(), parent_id: parentId, index: loc.index + 1, title: t("media.xmind.edit.new_topic") },
      { startRename: true },
    );
  };

  const deleteTopic = (topicId) => {
    const tid = topicId || selectedId;
    const sheet = currentSheet();
    const loc = findTopicLocation(sheet, tid);
    if (!loc || loc.isRoot) return;
    const fallbackId = loc.parent?.id
      ? String(loc.parent.id)
      : (sheet?.root_topic?.id ? String(sheet.root_topic.id) : "");
    editingId = "";
    applyOp({ op: "delete_topic", sheet_id: currentSheetId(), topic_id: tid }, { nextSelectId: fallbackId });
  };

  const moveTopic = (topicId, dstParentId) => {
    if (!topicId || !dstParentId || topicId === dstParentId) return;
    const sheet = currentSheet();
    const loc = findTopicLocation(sheet, topicId);
    if (!loc || loc.isRoot) return;
    if (isDescendantTopic(loc.node, dstParentId)) {
      setNotice("error", t("media.xmind.edit.cycle_blocked"));
      render();
      return;
    }
    getCollapsed(sheetIdx).delete(dstParentId);
    applyOp({ op: "move_topic", sheet_id: currentSheetId(), topic_id: topicId, parent_id: dstParentId }, { nextSelectId: topicId });
  };

  const renameTopic = (topicId, nextTitle) => {
    const trimmed = String(nextTitle ?? "").trim();
    const sheet = currentSheet();
    const loc = findTopicLocation(sheet, topicId);
    editingId = "";
    if (!loc || !trimmed || trimmed === String(loc.node.title || "")) {
      render();
      return;
    }
    applyOp({ op: "rename_topic", sheet_id: currentSheetId(), topic_id: topicId, title: trimmed }, { nextSelectId: topicId });
  };

  const commitMetadata = (meta, fields) => {
    const sid = currentSheetId();
    const tid = meta.id;
    const ops = [];
    const nextTitle = String(fields.title ?? "").trim();
    if (nextTitle && nextTitle !== meta.rawTitle) ops.push({ op: "rename_topic", sheet_id: sid, topic_id: tid, title: nextTitle });
    const nextNotes = String(fields.notes ?? "");
    if (nextNotes !== meta.notes) ops.push({ op: "set_notes", sheet_id: sid, topic_id: tid, notes: nextNotes });
    const nextLabels = fields.labels || [];
    if (JSON.stringify(nextLabels) !== JSON.stringify(meta.labels)) ops.push({ op: "set_labels", sheet_id: sid, topic_id: tid, labels: nextLabels });
    const nextMarkers = fields.markers || [];
    if (JSON.stringify(nextMarkers) !== JSON.stringify(meta.markers)) ops.push({ op: "set_markers", sheet_id: sid, topic_id: tid, markers: nextMarkers });
    const normalizedHref = normalizeSafeHttpUrl(String(fields.href ?? "").trim());
    if (normalizedHref === null) { setNotice("error", t("media.xmind.edit.unsafe_url")); render(); return; }
    if (normalizedHref !== meta.href) ops.push({ op: "set_href", sheet_id: sid, topic_id: tid, href: normalizedHref });
    for (const op of ops) {
      const r = model.apply(op);
      if (!r.ok) { setNotice("error", xmindErrorMessage(r.error)); render(); return; }
    }
    setNotice(ops.length ? "ok" : "", ops.length ? t("media.xmind.edit.staged_notice") : "");
    render();
  };

  const savePatch = async () => {
    if (!editMode || saving || !model.isDirty() || !ctx.mediaId) return;
    saving = true;
    setNotice("", "");
    render();
    try {
      const res = await fetch(`/api/media/${encodeURIComponent(ctx.mediaId)}/xmind/patch${projectQuery}`, {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/json", ...baseHeaders },
        body: JSON.stringify(model.buildPatchPayload()),
      });
      const payload = await res.json().catch(() => null);
      if (ctx.isStale?.()) return;
      saving = false;
      if (res.status === 409) {
        setNotice("conflict", payload?.error?.message || t("media.xmind.edit.conflict"));
        render();
        return;
      }
      if (!res.ok || !payload?.ok || !payload?.workbook) {
        setNotice("error", payload?.error?.message || t("media.xmind.edit.save_failed"));
        render();
        return;
      }
      model.commitSaved(payload.workbook, payload.revision || payload.revision_after || "");
      collapsedBySheet.clear();
      setNotice("ok", t("media.xmind.edit.saved"));
      render();
    } catch {
      if (ctx.isStale?.()) return;
      saving = false;
      setNotice("error", t("media.xmind.edit.save_failed"));
      render();
    }
  };

  const reloadLatest = async () => {
    if (!ctx.mediaId || saving) return;
    saving = true;
    render();
    try {
      const res = await fetch(`/api/media/${encodeURIComponent(ctx.mediaId)}/xmind${projectQuery}`, {
        credentials: "same-origin",
        headers: baseHeaders,
      });
      const payload = await res.json().catch(() => null);
      if (ctx.isStale?.()) return;
      saving = false;
      if (!res.ok || !payload?.ok || !payload?.workbook) {
        setNotice("error", payload?.error?.message || t("media.xmind.load_failed"));
        render();
        return;
      }
      model.commitSaved(payload.workbook, payload.revision || payload.workbook?.revision || "");
      collapsedBySheet.clear();
      editingId = "";
      setNotice("ok", t("media.xmind.edit.reloaded"));
      render();
    } catch {
      if (ctx.isStale?.()) return;
      saving = false;
      setNotice("error", t("media.xmind.load_failed"));
      render();
    }
  };

  const navigate = (key) => {
    const sheet = currentSheet();
    const loc = findTopicLocation(sheet, selectedId);
    if (!loc) return;
    if (key === "ArrowLeft" && loc.parent?.id) {
      selectedId = String(loc.parent.id);
      render();
    } else if (key === "ArrowRight" && Array.isArray(loc.node.children) && loc.node.children.length) {
      getCollapsed(sheetIdx).delete(selectedId);
      selectedId = String(loc.node.children[0].id || selectedId);
      render();
    } else if ((key === "ArrowUp" || key === "ArrowDown") && loc.list && loc.index >= 0) {
      const delta = key === "ArrowUp" ? -1 : 1;
      const next = loc.list[loc.index + delta];
      if (next?.id) { selectedId = String(next.id); render(); }
    }
  };

  const root = h("div", { class: "iv-xmind-stage", tabindex: "-1", dataset: { xmindReady: "1" } });
  const sheetTabs = h("div", { class: "iv-xmind-tabs", role: "tablist" });
  const body = h("div", { class: "iv-xmind-body" });

  root.addEventListener("keydown", (ev) => {
    if (!editMode) return;
    const mod = ev.ctrlKey || ev.metaKey;
    if (mod && ev.key.toLowerCase() === "s") {
      ev.preventDefault();
      savePatch();
      return;
    }
    if (isEditableTarget(ev.target)) return;
    if (mod && ev.key.toLowerCase() === "z") {
      ev.preventDefault();
      if (ev.shiftKey ? model.redo() : model.undo()) { setNotice("", ""); render(); }
      return;
    }
    if (mod && ev.key.toLowerCase() === "y") {
      ev.preventDefault();
      if (model.redo()) { setNotice("", ""); render(); }
      return;
    }
    if (ev.key === "Tab") { ev.preventDefault(); addChild(selectedId); }
    else if (ev.key === "Enter") { ev.preventDefault(); addSibling(selectedId); }
    else if (ev.key === "F2") { ev.preventDefault(); if (selectedId) { editingId = selectedId; render(); } }
    else if (ev.key === "Delete" || ev.key === "Backspace") { ev.preventDefault(); deleteTopic(selectedId); }
    else if (ev.key === "ArrowLeft" || ev.key === "ArrowRight" || ev.key === "ArrowUp" || ev.key === "ArrowDown") {
      ev.preventDefault();
      navigate(ev.key);
    }
  });

  const makeInlineEditor = (topicId, initialTitle) => {
    const inp = h("input", { class: "iv-xmind-inline-input", type: "text", value: initialTitle, maxlength: "512" });
    let finished = false;
    const finish = (commit) => {
      if (finished) return;
      finished = true;
      renameTopic(topicId, commit ? inp.value : initialTitle);
    };
    inp.addEventListener("click", (ev) => ev.stopPropagation());
    inp.addEventListener("dblclick", (ev) => ev.stopPropagation());
    inp.addEventListener("pointerdown", (ev) => ev.stopPropagation());
    inp.addEventListener("keydown", (ev) => {
      ev.stopPropagation();
      if (ev.key === "Enter" && !ev.isComposing) { ev.preventDefault(); finish(true); }
      else if (ev.key === "Escape") { ev.preventDefault(); finish(false); }
    });
    inp.addEventListener("blur", () => finish(true));
    activeInlineInput = inp;
    return inp;
  };

  const render = () => {
    activeInlineInput = null;
    const workbook = model.getWorkbook();
    const sheets = currentSheets();
    const sheet = currentSheet();
    const collapsed = getCollapsed(sheetIdx);
    const flat = flattenSheetForMindLayout(sheet, { includeFloating: true });
    if (!selectedId || !flat.metaById.has(selectedId)) {
      selectedId = sheet?.root_topic?.id ? String(sheet.root_topic.id) : "";
    }
    const dirtyCount = model.getDirtyCount();
    const totalTopics = sheets.reduce((acc, sh) => acc + countSheetTopics(sh), 0);

    sheetTabs.replaceChildren(...sheets.map((sh, i) => h("button", {
      class: `iv-xmind-tab${i === sheetIdx ? " is-active" : ""}`,
      type: "button",
      role: "tab",
      "aria-selected": i === sheetIdx ? "true" : "false",
      onclick: () => { sheetIdx = i; selectedId = ""; editingId = ""; zoom = 1; panX = 28; panY = 28; render(); },
    }, sh.title || t("media.xmind.sheet_n", { n: i + 1 }))));

    const toolbar = h("div", { class: "iv-xmind-bar" },
      h("span", { class: `iv-xmind-badge${editMode ? " is-edit" : ""}` }, icon(editMode ? "edit" : "shield", "sm"),
        editMode ? t("media.xmind.edit.badge") : t("media.xmind.readonly_badge")),
      h("span", { class: "iv-xmind-stats" }, t("media.xmind.stats", { s: sheets.length, n: totalTopics })),
      h("button", {
        class: `btn sm ${editMode ? "primary" : "ghost"}`,
        type: "button",
        onclick: () => { editMode = !editMode; editingId = ""; setNotice("", ""); render(); root.focus?.(); },
      }, editMode ? t("media.xmind.edit.exit_edit") : t("media.xmind.edit.enter_edit")),
      editMode ? h("div", { class: "iv-xmind-edit-tools" },
        h("button", { class: "btn sm ghost", type: "button", disabled: !model.canUndo() ? "disabled" : null, title: t("media.xmind.edit.undo"), onclick: () => { if (model.undo()) render(); } }, t("media.xmind.edit.undo")),
        h("button", { class: "btn sm ghost", type: "button", disabled: !model.canRedo() ? "disabled" : null, title: t("media.xmind.edit.redo"), onclick: () => { if (model.redo()) render(); } }, t("media.xmind.edit.redo")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => addChild(selectedId) }, t("media.xmind.edit.add_child")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => addSibling(selectedId) }, t("media.xmind.edit.add_sibling")),
        dirtyCount > 0 ? h("span", { class: "iv-xmind-dirty" }, t("media.xmind.edit.unsaved", { n: dirtyCount })) : null,
        dirtyCount > 0 ? h("button", { class: "btn sm ghost", type: "button", disabled: saving ? "disabled" : null, onclick: () => { model.discard(); editingId = ""; setNotice("", ""); render(); } }, t("media.xmind.edit.discard")) : null,
        h("button", { class: "btn sm primary", type: "button", disabled: !dirtyCount || saving ? "disabled" : null, onclick: savePatch }, saving ? t("media.xmind.edit.saving") : t("media.xmind.edit.save")),
      ) : null,
      h("span", { class: "iv-spacer" }),
      h("div", { class: "iv-doc-mode-seg", role: "group" },
        h("button", { class: `btn sm ${viewMode === "map" ? "primary" : "ghost"}`, type: "button", onclick: () => { viewMode = "map"; render(); } }, t("media.xmind.view_map")),
        h("button", { class: `btn sm ${viewMode === "outline" ? "primary" : "ghost"}`, type: "button", onclick: () => { viewMode = "outline"; render(); } }, t("media.xmind.view_outline"))),
      viewMode === "map" ? h("div", { class: "iv-xmind-zoom" },
        h("button", { class: "btn sm ghost", type: "button", title: t("media.xmind.zoom_out"), onclick: () => { zoom = Math.max(MIN_ZOOM, +(zoom - 0.15).toFixed(2)); render(); } }, "−"),
        h("span", { class: "iv-xmind-zoom-pct" }, `${Math.round(zoom * 100)}%`),
        h("button", { class: "btn sm ghost", type: "button", title: t("media.xmind.zoom_in"), onclick: () => { zoom = Math.min(MAX_ZOOM, +(zoom + 0.15).toFixed(2)); render(); } }, "+"),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => { zoom = 1; panX = 28; panY = 28; render(); } }, t("media.xmind.fit")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => { collapsed.clear(); render(); } }, t("media.xmind.expand_all")),
      ) : null,
    );

    const statusBar = statusText ? h("div", { class: `iv-xmind-status is-${statusKind || "ok"}`, role: statusKind === "error" || statusKind === "conflict" ? "alert" : "status" },
      h("span", {}, statusText),
      statusKind === "conflict" ? h("button", { class: "btn sm primary", type: "button", onclick: reloadLatest }, t("media.xmind.edit.reload_latest")) : null,
    ) : null;

    const attachDropHandlers = (el, targetId, isValidTarget) => {
      if (!editMode) return;
      el.addEventListener("dragover", (ev) => {
        if (!dragTopicId || dragTopicId === targetId) return;
        ev.preventDefault();
        el.classList.toggle("is-drop-target", isValidTarget);
        el.classList.toggle("is-drop-invalid", !isValidTarget);
      });
      el.addEventListener("dragleave", () => { el.classList.remove("is-drop-target", "is-drop-invalid"); });
      el.addEventListener("drop", (ev) => {
        ev.preventDefault();
        el.classList.remove("is-drop-target", "is-drop-invalid");
        const srcId = dragTopicId;
        dragTopicId = "";
        if (srcId && srcId !== targetId) moveTopic(srcId, targetId);
      });
    };

    let mainPane;
    if (viewMode === "outline") {
      const rows = outlineRows(sheet);
      mainPane = h("div", { class: "iv-xmind-outline", role: "tree" },
        ...rows.map((row) => {
          const isEditing = editMode && editingId === row.id;
          const rowEl = h("div", {
            class: `iv-xmind-outline-row${row.id === selectedId ? " is-selected" : ""}${row.isFloating ? " is-floating" : ""}`,
            role: "treeitem",
            tabindex: "0",
            draggable: editMode && !row.isRoot && !isEditing ? "true" : null,
            style: `padding-left:${14 + row.depth * 20}px`,
            onclick: () => { selectedId = row.id; render(); },
            ondblclick: () => { if (editMode) { selectedId = row.id; editingId = row.id; render(); } },
          },
            h("span", { class: "iv-xmind-outline-dot" }),
            isEditing ? makeInlineEditor(row.id, row.rawTitle) : h("span", { class: "iv-xmind-outline-title" }, row.title),
            row.labels.length ? h("span", { class: "iv-xmind-outline-meta" }, row.labels.join(", ")) : null,
            row.notes ? h("span", { class: "iv-xmind-mini-dot", title: t("media.xmind.notes") }, "N") : null, // i18n-ignore: compact indicator
          );
          if (editMode && !row.isRoot) {
            rowEl.addEventListener("dragstart", () => { dragTopicId = row.id; });
            rowEl.addEventListener("dragend", () => { dragTopicId = ""; });
          }
          const dragLoc = dragTopicId ? findTopicLocation(sheet, dragTopicId) : null;
          attachDropHandlers(rowEl, row.id, Boolean(dragLoc && !isDescendantTopic(dragLoc.node, row.id)));
          return rowEl;
        }),
      );
    } else {
      mindLayout(flat.nodes, flat.edges, { align: "left", collapsed, showImages: false });
      const visibleIds = collectVisibleIds(sheet, collapsed);
      const visibleNodes = flat.nodes.filter((n) => visibleIds.has(n.id));
      const byId = new Map(visibleNodes.map((n) => [n.id, n]));
      let maxX = 520;
      let maxY = 340;
      for (const n of visibleNodes) {
        maxX = Math.max(maxX, n.x + n.w / 2 + 80);
        maxY = Math.max(maxY, n.y + n.h / 2 + 80);
      }

      const svg = svgEl("svg", { class: "iv-xmind-edges", width: Math.ceil(maxX), height: Math.ceil(maxY), viewBox: `0 0 ${Math.ceil(maxX)} ${Math.ceil(maxY)}` });
      for (const e of flat.edges) {
        const a = byId.get(e.target); // parent (part_of points child -> parent)
        const b = byId.get(e.source); // child
        if (!a || !b) continue;
        const x1 = a.x + a.w / 2;
        const y1 = a.y;
        const x2 = b.x - b.w / 2;
        const y2 = b.y;
        const mx = (x1 + x2) / 2;
        svg.appendChild(svgEl("path", { d: `M ${x1} ${y1} C ${mx} ${y1}, ${mx} ${y2}, ${x2} ${y2}`, class: "iv-xmind-edge" }));
      }

      const cards = visibleNodes.map((n) => {
        const meta = flat.metaById.get(n.id);
        const hasKids = (flat.childCountById.get(n.id) || 0) > 0;
        const isFolded = collapsed.has(n.id);
        const isEditing = editMode && editingId === n.id;
        const depthCls = n.mindDepth === 0 ? "is-root" : n.mindDepth === 1 ? "is-d1" : "is-leaf";
        const cardEl = h("div", {
          class: `iv-xmind-card ${depthCls}${n.id === selectedId ? " is-selected" : ""}${n.isFloating ? " is-floating" : ""}${isEditing ? " is-editing" : ""}`,
          style: `left:${Math.round(n.x - n.w / 2)}px;top:${Math.round(n.y - n.h / 2)}px;width:${Math.round(n.w)}px;min-height:${Math.round(n.h)}px`,
          role: "button",
          tabindex: "0",
          draggable: editMode && !meta?.isRoot && !isEditing ? "true" : null,
          dataset: { topicId: n.id },
          onclick: (ev) => { ev.stopPropagation(); if (!isEditing) { selectedId = n.id; render(); root.focus?.(); } },
          ondblclick: (ev) => { ev.stopPropagation(); if (editMode) { selectedId = n.id; editingId = n.id; render(); } },
        },
          isEditing ? makeInlineEditor(n.id, meta?.rawTitle ?? n.title) : h("div", { class: "iv-xmind-card-title" }, meta?.title || n.title),
          (!isEditing && (meta?.labels?.length || meta?.notes || meta?.href)) ? h("div", { class: "iv-xmind-card-meta" },
            meta?.labels?.slice(0, 2).map((lbl) => h("span", { class: "iv-xmind-mini-tag" }, lbl)),
            meta?.notes ? h("span", { class: "iv-xmind-mini-dot", title: t("media.xmind.notes") }, "N") : null, // i18n-ignore: compact indicator
            meta?.href ? h("span", { class: "iv-xmind-mini-dot", title: t("media.xmind.link") }, "↗") : null,
          ) : null,
          hasKids ? h("button", {
            class: "iv-xmind-fold",
            type: "button",
            title: isFolded ? t("media.xmind.expand_branch") : t("media.xmind.collapse_branch"),
            "aria-label": isFolded ? t("media.xmind.expand_branch") : t("media.xmind.collapse_branch"),
            onclick: (ev) => {
              ev.stopPropagation();
              if (collapsed.has(n.id)) collapsed.delete(n.id);
              else collapsed.add(n.id);
              render();
            },
          }, isFolded ? `+${meta.childCount}` : "−") : null,
        );
        if (editMode && !meta?.isRoot) {
          cardEl.addEventListener("dragstart", () => { dragTopicId = n.id; });
          cardEl.addEventListener("dragend", () => { dragTopicId = ""; });
        }
        const dragLoc = dragTopicId ? findTopicLocation(sheet, dragTopicId) : null;
        attachDropHandlers(cardEl, n.id, Boolean(dragLoc && !isDescendantTopic(dragLoc.node, n.id)));
        return cardEl;
      });

      const inner = h("div", {
        class: "iv-xmind-canvas-inner",
        style: `width:${Math.ceil(maxX)}px;height:${Math.ceil(maxY)}px;transform:translate(${panX}px,${panY}px) scale(${zoom})`,
      }, svg, ...cards);

      const viewport = h("div", { class: "iv-xmind-viewport" }, inner);
      let drag = null;
      viewport.addEventListener("pointerdown", (ev) => {
        if (ev.target?.closest?.(".iv-xmind-card, button, a, input")) return;
        drag = { sx: ev.clientX, sy: ev.clientY, px: panX, py: panY };
        viewport.setPointerCapture?.(ev.pointerId);
      });
      viewport.addEventListener("pointermove", (ev) => {
        if (!drag) return;
        panX = drag.px + (ev.clientX - drag.sx);
        panY = drag.py + (ev.clientY - drag.sy);
        inner.style.transform = `translate(${panX}px,${panY}px) scale(${zoom})`;
      });
      const endDrag = () => { drag = null; };
      viewport.addEventListener("pointerup", endDrag);
      viewport.addEventListener("pointercancel", endDrag);
      viewport.addEventListener("wheel", (ev) => {
        if (!ev.ctrlKey && !ev.metaKey) return;
        ev.preventDefault();
        const next = Math.max(MIN_ZOOM, Math.min(MAX_ZOOM, +(zoom + (ev.deltaY < 0 ? 0.1 : -0.1)).toFixed(2)));
        if (next !== zoom) { zoom = next; inner.style.transform = `translate(${panX}px,${panY}px) scale(${zoom})`; }
      }, { passive: false });
      mainPane = viewport;
    }

    const activeMeta = flat.metaById.get(selectedId) || null;
    const detail = editMode
      ? buildEditDetailPane(activeMeta, { addChild, addSibling, deleteTopic, commitMetadata, onClose: () => { selectedId = ""; render(); } })
      : buildReadonlyDetailPane(activeMeta, () => { selectedId = ""; render(); });
    body.replaceChildren(mainPane, detail);

    const warnings = Array.isArray(workbook.warnings) ? workbook.warnings : [];
    const warnBar = warnings.length ? h("div", { class: "iv-xmind-warnings" },
      h("span", { class: "iv-xmind-warn-label" }, t("media.xmind.warnings_prefix")),
      warnings.map(warningLabel).join(" · ")) : null;

    root.replaceChildren(...[toolbar, statusBar, sheets.length > 1 ? sheetTabs : null, body, warnBar].filter(Boolean));
    if (activeInlineInput && typeof queueMicrotask === "function") {
      const target = activeInlineInput;
      queueMicrotask(() => { target.focus?.(); target.select?.(); });
    }
  };

  stage.replaceChildren(root);
  render();
}
