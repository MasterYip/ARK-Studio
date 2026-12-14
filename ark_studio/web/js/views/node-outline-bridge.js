// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Bridge between node-editor.js and editor.js for ARK node tab Outline &
// Timeline integration: caches parsed node Markdown headings, builds docInfo
// snapshots, jumps to headings in Preview/Split/Source modes, and syncs node
// toolbar history state.

import { outlineFor } from "../outline-model.js";
import { lineRange } from "../node-reveal.js";
import { activeNodeBody } from "../editor-node-panels-model.js";

const nodeStates = new Map();     // tab key -> node-editor state object
const nodeRepainters = new Map(); // tab key -> () => void
const nodeViews = new Set();      // mounted node tab view bindings
const outlineCache = new Map();   // tab key -> { content, rev, items, version }
const historyEnabled = new Map(); // uid -> boolean (latest known node history state)

export function registerNodeState(key, state, repaintFn = null) {
  if (key && state) nodeStates.set(key, state);
  if (key && typeof repaintFn === "function") nodeRepainters.set(key, repaintFn);
}

export function unregisterNodeState(key) {
  nodeStates.delete(key);
  nodeRepainters.delete(key);
  outlineCache.delete(key);
}

export function getNodeState(key) {
  return key ? nodeStates.get(key) || null : null;
}

export function repaintNodeState(key) {
  const fn = key ? nodeRepainters.get(key) : null;
  if (typeof fn === "function") fn();
}

export function isNodeHistoryEnabled(uid) {
  return uid && historyEnabled.has(uid) ? historyEnabled.get(uid) : null;
}

export function registerNodeView(entry) {
  for (const item of [...nodeViews]) {
    if (!item.scroller?.isConnected) nodeViews.delete(item);
  }
  if (entry) {
    nodeViews.add(entry);
    const uid = entry.state?.unit?.uid || entry.state?.uid;
    if (uid && historyEnabled.has(uid)) syncNodeHistoryToolbar(uid, historyEnabled.get(uid));
  }
}

function cachedNodeOutline(key, body, rev = "") {
  const text = String(body || "");
  const cached = outlineCache.get(key);
  if (cached && cached.content === text && cached.rev === rev) return cached;
  const next = {
    content: text,
    rev,
    items: outlineFor(text, { viewer: "node", language: "markdown" }),
    version: (cached?.version || 0) + 1,
  };
  outlineCache.set(key, next);
  return next;
}

export function buildNodeDocInfo({ tab, groupId, line, collapsed, currentIndex, projectId = "" }) {
  const state = nodeStates.get(tab.key) || null;
  const loading = !state || state.status === "loading";
  const ready = Boolean(state && state.status === "ready");
  const revId = state?.viewingRev?.id || "";
  const body = ready ? activeNodeBody(state) : "";
  const outline = ready ? cachedNodeOutline(tab.key, body, revId) : { items: [], version: 0 };
  const items = outline.items;
  return {
    key: tab.key,
    tab,
    groupId,
    viewer: "node",
    language: "markdown",
    supported: ready || loading,
    items,
    line,
    loading,
    version: outline.version,
    collapsed,
    current: currentIndex(items, line),
    historyPath: "",
    rev: revId,
    dirty: Boolean(tab?.dirty),
    nodeUid: state?.unit?.uid || tab.uid || "",
    nodeUnit: state?.unit || { uid: tab.uid, title: tab.title },
    projectId: state?.projectId || projectId || "",
  };
}

function findHeadingElement(previewPane, item, index) {
  if (!previewPane) return null;
  const byLine = previewPane.querySelector(`h1[data-source-line="${item.line}"], h2[data-source-line="${item.line}"], h3[data-source-line="${item.line}"], h4[data-source-line="${item.line}"], h5[data-source-line="${item.line}"], h6[data-source-line="${item.line}"]`)
    || previewPane.querySelector(`[data-source-line="${item.line}"]`);
  if (byLine) return byLine;
  if (item.slug && typeof CSS !== "undefined" && typeof CSS.escape === "function") {
    const bySlug = previewPane.querySelector(`[data-anchor="${CSS.escape(item.slug)}"]`);
    if (bySlug) return bySlug;
  }
  if (index >= 0) {
    const headings = previewPane.querySelectorAll("h1, h2, h3, h4, h5, h6");
    if (headings[index]) return headings[index];
  }
  return null;
}

function flashElement(el) {
  if (!el) return;
  el.classList.remove("ed-jump-flash");
  void el.offsetWidth;
  el.classList.add("ed-jump-flash");
}

function scrollContainerTo(container, target, offset = 16) {
  if (!container || !target) return;
  const top = target.getBoundingClientRect().top - container.getBoundingClientRect().top + container.scrollTop - offset;
  const clamped = Math.max(0, top);
  if (typeof container.scrollTo === "function") {
    container.scrollTo({ top: clamped, behavior: "smooth" });
  } else {
    container.scrollTop = clamped;
  }
}

function jumpSourceToLine(source, line) {
  if (!source) return;
  const range = lineRange(source.value || "", line || 1);
  if (range) {
    source.focus({ preventScroll: true });
    source.setSelectionRange(range.start, range.end);
  }
  const lineHeight = parseFloat(getComputedStyle(source).lineHeight) || 20;
  const targetTop = Math.max(0, ((line || 1) - 1) * lineHeight - source.clientHeight / 3);
  if (typeof source.scrollTo === "function") {
    source.scrollTo({ top: targetTop, behavior: "smooth" });
  } else {
    source.scrollTop = targetTop;
  }
}

function ensureBodyVisible(scroller, bodyWrap) {
  if (!scroller || !bodyWrap) return;
  const sRect = scroller.getBoundingClientRect();
  const bRect = bodyWrap.getBoundingClientRect();
  if (bRect.top < sRect.top || bRect.top > sRect.bottom - 80) {
    scrollContainerTo(scroller, bodyWrap, 12);
  }
}

/** Scroll the focused node tab to the selected outline heading in Preview, Split, or Source mode. */
export function jumpToNodeHeading(key, groupId, item, index = -1) {
  if (!item) return false;
  for (const entry of [...nodeViews]) {
    if (!entry.scroller?.isConnected) nodeViews.delete(entry);
  }
  const matching = [...nodeViews].filter((entry) => entry.state?.key === key);
  const view = matching.find((entry) => entry.group === groupId) || matching[0];
  if (!view) return false;
  const mode = view.pane?.mode || "preview";
  const now = typeof performance !== "undefined" ? performance.now() : Date.now();
  if (view.sourceSync) view.sourceSync.ignoreUntil = now + 280;
  if (view.previewSync) view.previewSync.ignoreUntil = now + 280;

  if (mode === "preview") {
    const target = findHeadingElement(view.previewPane, item, index);
    if (target) {
      scrollContainerTo(view.scroller, target, 16);
      flashElement(target);
      return true;
    }
    ensureBodyVisible(view.scroller, view.bodyWrap);
    return true;
  }

  ensureBodyVisible(view.scroller, view.bodyWrap);
  jumpSourceToLine(view.source, item.line);

  if (mode === "split") {
    const target = findHeadingElement(view.previewPane, item, index);
    if (target) {
      scrollContainerTo(view.previewPane, target, 12);
      flashElement(target);
    } else if (view.previewPane) {
      const totalLines = Math.max(1, (view.source?.value || "").split(/\r\n|\r|\n/).length);
      const frac = Math.max(0, ((item.line || 1) - 1) / totalLines);
      const top = Math.max(0, frac * view.previewPane.scrollHeight - view.previewPane.clientHeight / 3);
      if (typeof view.previewPane.scrollTo === "function") {
        view.previewPane.scrollTo({ top, behavior: "smooth" });
      } else {
        view.previewPane.scrollTop = top;
      }
    }
  }
  return true;
}

/** Reflect whether node history recording is enabled on any visible node tab toolbar button. */
export function syncNodeHistoryToolbar(uid, enabled) {
  if (!uid) return;
  historyEnabled.set(uid, Boolean(enabled));
  if (typeof document === "undefined") return;
  const selector = typeof CSS !== "undefined" && typeof CSS.escape === "function"
    ? `[data-node-history-btn="${CSS.escape(uid)}"]`
    : `[data-node-history-btn="${uid}"]`;
  for (const btn of document.querySelectorAll(selector)) {
    btn.classList.toggle("on", Boolean(enabled));
    btn.setAttribute("aria-pressed", enabled ? "true" : "false");
  }
}
