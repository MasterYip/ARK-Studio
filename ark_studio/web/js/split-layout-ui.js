// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Recursive Split-Pane DOM Renderer & Native Widget Bridge (T-0289 / P1.2).
//
// Renders any `split-layout-model.js` binary tree into a responsive flex layout
// with draggable resize sashes, pane headers (split right/down, collapse,
// maximize, close, widget switch), localStorage persistence, and narrow-screen
// stack fallback.
//
// Native Widget Bridge mounts real ARK host components directly inside panes:
//   - "body":       rendered Markdown + KaTeX + media lightbox
//   - "comments":   live `commentsSection` with replies, resolve, and review actions
//   - "media":      unit attachment thumbnails/list + lightbox
//   - "review-bar": live `reviewPanel` + accept / send-back actions
//   - "outline":    unit metadata facts + clickable Markdown heading outline + links
//   - "custom":     sanitized HTML or sandboxed iframe

import { h, clear, richText, adoptIntoPage, typeColor, statusColor, fmtDate, isImageUrl } from "./dom.js";
import { t, typeLabel, statusLabel, impLabel } from "./i18n.js";
import { icon } from "./icons.js";
import { api, mediaUrl, authenticatedUrl } from "./api.js";
import { openImageLightbox, openMediaLightbox } from "./image-viewer.js";
import { mediaDocKind } from "./image-viewer-model.js";
import { mediaSource, mediaPreviewable } from "./editor-media.js";
import { mediaKinds } from "./node-model.js";
import { commentsSection } from "./comments.js";
import { reviewPanel, acceptUnit, sendBackUnit } from "./needs-ui.js";
import { canDecideReview, reviewAcceptLabelKey } from "./review-model.js";
import { assigneeLabel } from "./assignee.js";
import { sanitizeRichHtml } from "./rich-html.js";
import {
  splitPane, closePane, resizeSplit, toggleCollapsePane, maximizePane, updatePane,
  countPanes, getMaximizedPane, serializeSplitTree, deserializeSplitTree, clampRatio,
} from "./split-layout-model.js";

const WIDGET_LABELS = {
  body: "split.widget.body",
  comments: "split.widget.comments",
  media: "split.widget.media",
  "review-bar": "split.widget.review",
  outline: "split.widget.outline",
  custom: "split.widget.custom",
};

const WIDGET_ICONS = {
  body: "file",
  comments: "message",
  media: "image",
  "review-bar": "check",
  outline: "list",
  custom: "puzzle",
};

const SWITCHABLE_WIDGETS = ["outline", "body", "comments", "media", "review-bar"];

function widgetTitle(pane) {
  if (pane.title) return pane.title;
  const kind = pane.widget?.kind || "custom";
  return WIDGET_LABELS[kind] ? t(WIDGET_LABELS[kind]) : pane.id;
}

function extractHeadings(markdown = "") {
  const headings = [];
  let inFence = false;
  for (const line of String(markdown || "").split("\n")) {
    const trimmed = line.trim();
    if (/^```/.test(trimmed)) { inFence = !inFence; continue; }
    if (inFence) continue;
    const m = /^(#{1,4})\s+(.+?)\s*#*$/.exec(trimmed);
    if (m) headings.push({ level: m[1].length, text: m[2].trim() });
  }
  return headings;
}

function buildReviewConfig(ctx, unit, onReload) {
  if (!ctx || !unit) return null;
  let mobilePermission = "";
  try { mobilePermission = localStorage.getItem("ark.mobile.permission") || ""; } catch { /* ignore */ }
  if (!canDecideReview(unit, { permission: ctx.S?.project?.permission, mobilePermission })) return null;
  return {
    acceptLabel: t(reviewAcceptLabelKey(unit)),
    accept: (text, clearInput) => acceptUnit(ctx, unit, { initial: text, onDone: () => { clearInput(); onReload?.(); } }),
    sendBack: (text, clearInput) => sendBackUnit(ctx, unit, { initial: text, onDone: () => { clearInput(); onReload?.(); } }),
  };
}

function renderBodyWidget(container, unit, ctx) {
  if (!unit) {
    container.appendChild(h("div", { class: "ark-split-empty muted" }, t("split.no_unit")));
    return;
  }
  const head = h("div", { class: "ark-split-unit-head" },
    h("div", { class: "ark-split-unit-badges" },
      h("span", { class: "type-badge", style: { "--type-color": typeColor(unit.type) } }, typeLabel(unit.type)),
      h("span", { class: "uid" }, unit.uid || ""),
      h("span", { class: "status-pill", style: { "--status-color": statusColor(unit.status) } }, h("i"), statusLabel(unit.status))),
    h("h3", { class: "ark-split-unit-title" }, unit.title || unit.uid || ""));

  const rich = unit.body
    ? richText(unit.body, { mediaKinds: mediaKinds(unit.media) })
    : h("p", { class: "muted" }, t("split.empty_body"));

  for (const img of rich.querySelectorAll("img.rich-img")) {
    img.style.cursor = "zoom-in";
    img.addEventListener("click", () => {
      openImageLightbox({ src: img.currentSrc || img.src, alt: img.alt, title: img.alt || unit.title });
    });
  }

  container.append(head, h("div", { class: "ark-split-rich-body read-body" }, rich));
  if (ctx && unit.uid) {
    container.dataset.unitUid = unit.uid;
  }
}

function renderCommentsWidget(container, unit, ctx, onReload) {
  if (!unit) {
    container.appendChild(h("div", { class: "ark-split-empty muted" }, t("split.no_unit")));
    return;
  }
  const review = buildReviewConfig(ctx, unit, onReload);
  const sec = commentsSection(unit, {
    heading: "h4",
    className: "read-section ark-split-comments-sec",
    ctx,
    review,
    onChange: (list) => {
      if (ctx?.S?.detail?.id === unit.id) ctx.S.detail.comments = list;
      unit.comments = list;
    },
  });
  sec.expandSection?.();
  container.appendChild(sec);
}

export function resolveSplitMediaUrl(item) {
  if (!item || typeof item !== "object") return "";
  const resolved = mediaUrl(item);
  if (resolved) return resolved;
  if (item.id !== undefined && item.id !== null && String(item.id).trim() !== "") {
    return authenticatedUrl(`/api/media/${encodeURIComponent(item.id)}/raw`);
  }
  return "";
}

function renderMediaWidget(container, unit, ctx = null) {
  if (!unit) {
    container.appendChild(h("div", { class: "ark-split-empty muted" }, t("split.no_unit")));
    return;
  }
  const items = Array.isArray(unit.media) ? unit.media : [];
  if (!items.length) {
    container.appendChild(h("div", { class: "ark-split-empty muted" }, t("split.no_media")));
    return;
  }
  const strip = h("div", { class: "ark-split-media-strip" });
  items.forEach((item, index) => {
    const src = resolveSplitMediaUrl(item);
    const caption = item.caption || item.filename || item.url || `#${index + 1}`;
    const isImg = Boolean(item.is_image || item.kind === "image" || isImageUrl(item.url || src));
    const card = h("button", {
      class: "ark-split-media-card",
      type: "button",
      title: caption,
      onclick: () => {
        if (mediaPreviewable(item) || mediaDocKind(item)) {
          openMediaLightbox({
            items,
            index,
            title: unit.title || unit.uid || "",
            srcOf: (m) => resolveSplitMediaUrl(m),
            onEdit: ctx?.openInEditor ? (m) => ctx.openInEditor(mediaSource(m, unit), { preview: true }) : undefined,
          });
        } else if (isImg && src) {
          openImageLightbox({ src, alt: caption, title: caption });
        }
      },
    },
      isImg && src
        ? h("img", { class: "ark-split-media-thumb", src, alt: caption, loading: "lazy" })
        : h("div", { class: "ark-split-media-file" }, icon("file", "sm"), h("span", null, item.kind || t("split.widget.media"))),
      h("span", { class: "ark-split-media-cap" }, caption));
    strip.appendChild(card);
  });
  container.appendChild(strip);
}

function renderReviewBarWidget(container, unit, ctx, onReload) {
  if (!unit) {
    container.appendChild(h("div", { class: "ark-split-empty muted" }, t("split.no_unit")));
    return;
  }
  const panel = ctx ? reviewPanel(ctx, unit) : null;
  if (panel) container.appendChild(panel);

  const review = buildReviewConfig(ctx, unit, onReload);
  if (review) {
    container.appendChild(h("div", { class: "ark-split-review-actions" },
      h("button", {
        class: "btn primary sm",
        type: "button",
        onclick: () => review.accept("", () => {}),
      }, icon("check", "sm"), review.acceptLabel),
      h("button", {
        class: "btn ghost sm",
        type: "button",
        onclick: () => review.sendBack("", () => {}),
      }, icon("reply", "sm"), t("needs.send_back"))));
  } else if (!panel) {
    container.appendChild(h("div", { class: "ark-split-empty muted" }, t("split.no_review")));
  }
}

function renderOutlineWidget(container, unit, { ctx, onHeadingClick } = {}) {
  if (!unit) {
    container.appendChild(h("div", { class: "ark-split-empty muted" }, t("split.no_unit")));
    return;
  }
  const fact = (label, value) => h("div", { class: "ark-split-fact" },
    h("span", { class: "muted" }, label),
    h("b", null, value || "—"));

  const facts = h("div", { class: "ark-split-facts" },
    fact(t("common.type"), typeLabel(unit.type)),
    fact(t("common.status"), statusLabel(unit.status)),
    fact(t("common.importance"), impLabel(unit.importance)),
    fact(t("assignee.label"), assigneeLabel(unit)),
    unit.created_at ? fact(t("common.created"), fmtDate(unit.created_at)) : null);

  const headings = extractHeadings(unit.body);
  const toc = h("div", { class: "ark-split-toc" },
    h("h4", null, t("split.outline_headings")),
    headings.length
      ? h("ul", { class: "ark-split-toc-list" },
        ...headings.map((hd) => h("li", { class: `lvl-${hd.level}` },
          h("button", {
            class: "ark-split-toc-btn",
            type: "button",
            onclick: () => onHeadingClick?.(hd.text),
          }, hd.text))))
      : h("div", { class: "muted ark-split-toc-empty" }, t("split.outline_empty")));

  const links = [...(unit.links_out || []).map((l) => l.target), ...(unit.links_in || []).map((l) => l.source)].filter(Boolean);
  const linkSec = links.length ? h("div", { class: "ark-split-toc" },
    h("h4", null, t("inspector.connections")),
    h("div", { class: "ark-split-links" },
      ...links.slice(0, 12).map((peer) => h("button", {
        class: "ark-split-link-chip",
        type: "button",
        title: peer.title || peer.uid,
        onclick: () => ctx?.openUnit?.(peer.uid),
      }, h("span", { class: "uid" }, peer.uid), h("span", null, peer.title || peer.uid))))) : null;

  container.append(...[facts, toc, linkSec].filter(Boolean));
}

function renderCustomWidget(container, widget, { onCleanup = null } = {}) {
  const html = String(widget?.html || "").trim();
  if (!html) {
    container.appendChild(h("div", { class: "ark-split-empty muted" }, t("split.custom_empty")));
    return;
  }
  if (/^\s*(?:<!doctype|<html\b)/i.test(html)) {
    const channel = `split-${Math.random().toString(36).slice(2)}-${Date.now().toString(36)}`;
    const iframe = h("iframe", {
      class: "ark-split-custom-frame",
      sandbox: "allow-scripts",
      referrerpolicy: "no-referrer",
      src: "plugin-frame.html",
      title: widget.viewId || widget.pluginId || t("split.widget.custom"),
    });
    const onMessage = (event) => {
      if (!iframe.isConnected) {
        window.removeEventListener("message", onMessage);
        return;
      }
      if (event.source !== iframe.contentWindow) return;
      const data = event.data;
      if (data?.type === "ark-plugin-frame") {
        const theme = document.documentElement.dataset.theme === "dark" ? "dark" : "light";
        iframe.contentWindow.postMessage({
          type: "ark-plugin-load",
          channel,
          html,
          granted: [],
          manifest: { id: String(widget.pluginId || "custom-pane"), name: String(widget.viewId || "Custom"), version: "1.0.0" },
          state: { visible: true, theme, lang: document.documentElement.lang || "en", location: "main" },
        }, "*");
        return;
      }
      const isValidEscape = (data?.type === "ark-plugin-escape" && data?.channel === channel)
        || (data?.type === "ark-split-escape" && (!data?.channel || data.channel === channel));
      if (isValidEscape && document.activeElement === iframe) {
        window.dispatchEvent(new CustomEvent("ark:split-escape", {
          detail: {
            pluginId: String(widget.pluginId || ""),
            fromSplitWidget: true,
            frame: iframe,
          },
        }));
      }
    };
    window.addEventListener("message", onMessage);
    onCleanup?.(() => window.removeEventListener("message", onMessage));
    container.appendChild(iframe);
    return;
  }
  const wrap = h("div", { class: "ark-split-custom-html" });
  wrap.appendChild(adoptIntoPage(sanitizeRichHtml(html)));
  container.appendChild(wrap);
}

/**
 * Mount a real ARK native widget (or sanitized custom widget) inside `container`.
 */
export function mountNativeWidget(container, widget, { ctx = null, unit = null, onReload = null, onHeadingClick = null, onCleanup = null } = {}) {
  clear(container);
  const kind = widget?.kind || "custom";
  const resolvedUnit = unit || ctx?.S?.detail || null;

  const paint = (targetUnit) => {
    clear(container);
    if (kind === "body") renderBodyWidget(container, targetUnit, ctx);
    else if (kind === "comments") renderCommentsWidget(container, targetUnit, ctx, onReload);
    else if (kind === "media") renderMediaWidget(container, targetUnit, ctx);
    else if (kind === "review-bar") renderReviewBarWidget(container, targetUnit, ctx, onReload);
    else if (kind === "outline") renderOutlineWidget(container, targetUnit, { ctx, onHeadingClick });
    else renderCustomWidget(container, widget, { onCleanup });
  };

  if (widget?.unit && widget.unit !== resolvedUnit?.uid && kind !== "custom") {
    container.appendChild(h("div", { class: "ark-split-empty muted" }, t("split.loading")));
    api.unit(widget.unit)
      .then((data) => {
        if (!container.isConnected) return;
        paint(data?.unit || data || null);
      })
      .catch(() => {
        if (container.isConnected) paint(resolvedUnit);
      });
    return;
  }

  paint(resolvedUnit);
}

// ------------------------------------------------ recursive split renderer

export function createSplitLayoutView({
  tree,
  defaultTree = null,
  ctx = null,
  unit = null,
  storageKey = "",
  onChange = null,
  customRenderer = null,
} = {}) {
  const initialTree = defaultTree || tree;
  let currentTree = (storageKey && (() => {
    try { return deserializeSplitTree(localStorage.getItem(storageKey), tree); } catch { return tree; }
  })()) || tree;
  let currentUnit = unit || ctx?.S?.detail || null;
  let destroyed = false;

  const root = h("div", { class: "ark-split-root" });
  const activeCleanups = [];
  let renderCleanups = [];
  const flushRenderCleanups = () => {
    for (const fn of renderCleanups) { try { fn(); } catch { /* ignore */ } }
    renderCleanups = [];
  };
  activeCleanups.push(flushRenderCleanups);

  const persist = (next) => {
    if (!storageKey) return;
    try { localStorage.setItem(storageKey, serializeSplitTree(next)); } catch { /* storage disabled */ }
  };

  const commit = (next) => {
    if (destroyed || !next || next === currentTree) return;
    currentTree = next;
    persist(currentTree);
    render();
    onChange?.(currentTree);
  };

  const reloadUnit = async () => {
    if (!currentUnit?.uid) return;
    try {
      const data = await api.unit(currentUnit.uid);
      if (destroyed) return;
      currentUnit = data?.unit || data || currentUnit;
      if (ctx?.S?.detail?.uid === currentUnit.uid) ctx.S.detail = currentUnit;
      render();
    } catch { /* ignore reload error */ }
  };

  const scrollToHeading = (headingText) => {
    const bodyEl = root.querySelector(".ark-split-rich-body");
    if (!bodyEl) return;
    const target = [...bodyEl.querySelectorAll("h1,h2,h3,h4,h5,h6")]
      .find((el) => el.textContent?.trim() === headingText);
    if (target) {
      target.scrollIntoView?.({ behavior: "smooth", block: "start" });
    }
  };

  function renderPane(pane, totalPanes) {
    const kind = pane.widget?.kind || "custom";
    const iconName = WIDGET_ICONS[kind] || "puzzle";
    const kindSelect = h("select", {
      class: "ark-split-widget-select",
      "aria-label": t("split.switch_widget"),
      title: t("split.switch_widget"),
      onchange: (e) => {
        const nextKind = e.target.value;
        commit(updatePane(currentTree, pane.id, {
          title: undefined,
          widget: { ...(pane.widget || {}), kind: nextKind },
        }));
      },
    },
      ...SWITCHABLE_WIDGETS.map((k) =>
        h("option", { value: k, selected: k === kind }, t(WIDGET_LABELS[k]))));

    const header = h("div", { class: "ark-split-pane-head" },
      h("div", { class: "ark-split-pane-title" },
        icon(iconName, "sm"),
        h("span", null, widgetTitle(pane))),
      h("div", { class: "ark-split-pane-actions" },
        kind !== "custom" ? kindSelect : null,
        h("button", {
          class: "icon-btn sm",
          type: "button",
          title: t("split.split_right"),
          "aria-label": t("split.split_right"),
          onclick: () => commit(splitPane(currentTree, pane.id, {
            direction: "horizontal",
            ratio: 0.5,
            newPane: { widget: { kind: kind === "body" ? "comments" : "body" } },
          })),
        }, icon("columns", "sm")),
        h("button", {
          class: "icon-btn sm",
          type: "button",
          title: t("split.split_down"),
          "aria-label": t("split.split_down"),
          onclick: () => commit(splitPane(currentTree, pane.id, {
            direction: "vertical",
            ratio: 0.6,
            newPane: { widget: { kind: kind === "media" ? "review-bar" : "media" } },
          })),
        }, icon("panel-bottom", "sm")),
        h("button", {
          class: "icon-btn sm",
          type: "button",
          title: t(pane.collapsed ? "split.expand" : "split.collapse"),
          "aria-label": t(pane.collapsed ? "split.expand" : "split.collapse"),
          onclick: () => commit(toggleCollapsePane(currentTree, pane.id)),
        }, icon(pane.collapsed ? "chevronRight" : "chevron", "sm")),
        h("button", {
          class: "icon-btn sm",
          type: "button",
          title: t(pane.maximized ? "split.restore" : "split.maximize"),
          "aria-label": t(pane.maximized ? "split.restore" : "split.maximize"),
          onclick: () => commit(maximizePane(currentTree, pane.id)),
        }, icon(pane.maximized ? "minimize" : "maximize", "sm")),
        totalPanes > 1 ? h("button", {
          class: "icon-btn sm",
          type: "button",
          title: t("split.close_pane"),
          "aria-label": t("split.close_pane"),
          onclick: () => commit(closePane(currentTree, pane.id, { keepLast: true })),
        }, icon("x", "sm")) : null));

    const body = h("div", { class: "ark-split-pane-body", hidden: Boolean(pane.collapsed) });
    if (!pane.collapsed) {
      if (typeof customRenderer === "function" && kind === "custom") {
        customRenderer(body, pane, { ctx, unit: currentUnit });
      } else {
        mountNativeWidget(body, pane.widget, {
          ctx,
          unit: currentUnit,
          onReload: reloadUnit,
          onHeadingClick: scrollToHeading,
          onCleanup: (fn) => renderCleanups.push(fn),
        });
      }
    }

    return h("section", {
      class: `ark-split-pane ${pane.collapsed ? "is-collapsed" : ""} ${pane.maximized ? "is-maximized" : ""}`.trim(),
      dataset: { paneId: pane.id, widgetKind: kind },
    }, header, body);
  }

  function renderNode(node, totalPanes) {
    if (!node) return h("div", { class: "ark-split-empty" });
    if (node.type === "pane") return renderPane(node, totalPanes);

    const isHoriz = node.direction === "horizontal";
    const splitEl = h("div", {
      class: `ark-split-node dir-${node.direction}`,
      dataset: { splitId: node.id },
    });
    const firstSlot = h("div", { class: "ark-split-slot first" }, renderNode(node.first, totalPanes));
    const secondSlot = h("div", { class: "ark-split-slot second" }, renderNode(node.second, totalPanes));

    const firstCollapsed = node.first?.type === "pane" && Boolean(node.first.collapsed);
    const secondCollapsed = node.second?.type === "pane" && Boolean(node.second.collapsed);
    if (firstCollapsed) {
      firstSlot.style.flex = "0 0 auto";
      secondSlot.style.flex = "1 1 0%";
    } else if (secondCollapsed) {
      firstSlot.style.flex = "1 1 0%";
      secondSlot.style.flex = "0 0 auto";
    } else {
      firstSlot.style.flex = `${node.ratio} 1 0%`;
      secondSlot.style.flex = `${1 - node.ratio} 1 0%`;
    }

    const sash = h("div", {
      class: `ark-split-sash dir-${node.direction}`,
      role: "separator",
      "aria-orientation": isHoriz ? "vertical" : "horizontal",
      tabindex: "0",
      title: t("split.drag_resize"),
    });

    sash.addEventListener("pointerdown", (ev) => {
      if (ev.button !== 0) return;
      ev.preventDefault();
      const rect = splitEl.getBoundingClientRect();
      const size = isHoriz ? rect.width : rect.height;
      if (size <= 0) return;
      let latestRatio = node.ratio;
      sash.classList.add("dragging");
      document.body.classList.add("ark-split-dragging");

      const onMove = (moveEv) => {
        const offset = isHoriz ? (moveEv.clientX - rect.left) : (moveEv.clientY - rect.top);
        latestRatio = clampRatio(offset / size, node.minRatio, node.maxRatio);
        firstSlot.style.flex = `${latestRatio} 1 0%`;
        secondSlot.style.flex = `${1 - latestRatio} 1 0%`;
      };
      const onUp = () => {
        sash.classList.remove("dragging");
        document.body.classList.remove("ark-split-dragging");
        window.removeEventListener("pointermove", onMove);
        window.removeEventListener("pointerup", onUp);
        commit(resizeSplit(currentTree, node.id, latestRatio));
      };
      window.addEventListener("pointermove", onMove);
      window.addEventListener("pointerup", onUp);
    });

    sash.addEventListener("dblclick", () => {
      commit(resizeSplit(currentTree, node.id, 0.5));
    });

    splitEl.append(firstSlot, sash, secondSlot);
    return splitEl;
  }

  function render() {
    if (destroyed) return;
    flushRenderCleanups();
    clear(root);
    const totalPanes = countPanes(currentTree);
    const maxed = getMaximizedPane(currentTree);
    if (maxed) {
      root.appendChild(renderPane(maxed, totalPanes));
      return;
    }
    root.appendChild(renderNode(currentTree, totalPanes));
  }

  const onCommentsChanged = (event) => {
    if (destroyed || !currentUnit?.uid) return;
    if (event.detail?.uid === currentUnit.uid && Array.isArray(event.detail.comments)) {
      currentUnit = { ...currentUnit, comments: event.detail.comments };
      render();
    }
  };
  const onReviewChanged = (event) => {
    if (destroyed || !currentUnit?.uid) return;
    if (event.detail?.uid === currentUnit.uid) reloadUnit();
  };
  window.addEventListener("ark:comments-changed", onCommentsChanged);
  window.addEventListener("ark:review-changed", onReviewChanged);
  activeCleanups.push(() => {
    window.removeEventListener("ark:comments-changed", onCommentsChanged);
    window.removeEventListener("ark:review-changed", onReviewChanged);
  });

  render();

  return {
    el: root,
    getTree: () => currentTree,
    setTree(nextTree) {
      if (!nextTree) return;
      currentTree = nextTree;
      persist(currentTree);
      render();
    },
    setUnit(nextUnit) {
      currentUnit = nextUnit || null;
      render();
    },
    resetLayout() {
      if (!initialTree) return;
      if (storageKey) {
        try { localStorage.removeItem(storageKey); } catch { /* ignore */ }
      }
      currentTree = initialTree;
      render();
      onChange?.(currentTree);
    },
    destroy() {
      if (destroyed) return;
      destroyed = true;
      for (const fn of activeCleanups) { try { fn(); } catch { /* ignore */ } }
      activeCleanups.length = 0;
      clear(root);
      root.remove();
    },
  };
}

// ------------------------------------------------ opt-in split workspace overlay

const activeWorkspaces = new Map(); // id -> { id, pluginId, close }

export function closeSplitWorkspace(id, opts = null) {
  const ownerPluginId = opts && typeof opts === "object" && opts.pluginId !== undefined
    ? String(opts.pluginId || "")
    : null;
  const allowed = (rec) => ownerPluginId === null || rec.pluginId === ownerPluginId;
  if (!id) {
    const list = [...activeWorkspaces.values()];
    for (let i = list.length - 1; i >= 0; i -= 1) {
      if (allowed(list[i])) {
        list[i].close();
        return true;
      }
    }
    return false;
  }
  const rec = activeWorkspaces.get(String(id || ""));
  if (!rec || !allowed(rec)) return false;
  rec.close();
  return true;
}

export function closeAllSplitWorkspacesForPlugin(pluginId) {
  const pid = String(pluginId || "");
  for (const rec of [...activeWorkspaces.values()]) {
    if (rec.pluginId === pid) rec.close();
  }
}

export function listActiveSplitWorkspaces() {
  return [...activeWorkspaces.keys()];
}

export function openSplitWorkspace({
  id = "split-workspace",
  title = "",
  tree,
  defaultTree = null,
  unit = null,
  ctx = null,
  storageKey = "",
  pluginId = "",
  onClose = null,
} = {}) {
  const key = String(id || "split-workspace");
  if (activeWorkspaces.has(key)) closeSplitWorkspace(key);

  const view = createSplitLayoutView({
    tree,
    defaultTree: defaultTree || tree,
    ctx,
    unit,
    storageKey,
  });

  const resolvedUnit = unit || ctx?.S?.detail || null;
  let closed = false;

  const close = () => {
    if (closed) return;
    closed = true;
    activeWorkspaces.delete(key);
    document.removeEventListener("keydown", onEsc);
    window.removeEventListener("message", onFrameMessage);
    window.removeEventListener("ark:split-escape", onSplitEscape);
    view.destroy();
    overlay.remove();
    onClose?.();
  };

  const canCloseOnEscape = () => {
    if (document.querySelector(".modal-backdrop, .lightbox-backdrop")) return false;
    const keys = [...activeWorkspaces.keys()];
    return keys.length > 0 && keys[keys.length - 1] === key;
  };

  const onEsc = (e) => {
    if (e.key === "Escape" && !e.defaultPrevented && !e.isComposing) {
      if (!canCloseOnEscape()) return;
      e.preventDefault();
      close();
    }
  };

  const onFrameMessage = (event) => {
    if (event?.data?.type !== "ark-split-escape") return;
    const frames = [...overlay.querySelectorAll("iframe")];
    const match = frames.find((f) => f.contentWindow === event.source);
    if (!match || document.activeElement !== match) return;
    if (!canCloseOnEscape()) return;
    close();
  };

  const onSplitEscape = (event) => {
    if (!canCloseOnEscape()) return;
    const top = activeWorkspaces.get(key);
    if (!top) return;
    const detail = event?.detail || {};
    if (detail.fromSplitWidget === true) {
      if (detail.frame && !overlay.contains(detail.frame)) return;
      close();
      return;
    }
    if (detail.pluginId) {
      if (!top.pluginId || top.pluginId !== detail.pluginId) return;
      close();
      return;
    }
    const active = document.activeElement;
    if (active && overlay.contains(active)) close();
  };

  const overlay = h("div", {
    class: "ark-split-workspace-overlay",
    role: "dialog",
    "aria-modal": "true",
    "aria-label": title || t("split.workspace_title"),
    tabindex: "-1",
    dataset: { workspaceId: key, ...(pluginId ? { pluginId } : {}) },
  },
    h("div", { class: "ark-split-workspace-bar" },
      h("div", { class: "ark-split-workspace-ident" },
        icon("columns", "sm"),
        h("strong", null, title || t("split.workspace_title")),
        resolvedUnit?.uid ? h("span", { class: "pill" }, `${resolvedUnit.uid} · ${resolvedUnit.title || ""}`) : null),
      h("div", { class: "ark-split-workspace-actions" },
        h("button", {
          class: "btn ghost sm",
          type: "button",
          onclick: () => view.resetLayout(),
        }, icon("refresh", "sm"), t("split.reset_layout")),
        h("button", {
          class: "icon-btn",
          type: "button",
          title: t("action.close"),
          "aria-label": t("action.close"),
          onclick: close,
        }, icon("x", "sm")))),
    h("div", { class: "ark-split-workspace-body" }, view.el));

  const mountRoot = document.getElementById("overlay-root") || document.body;
  mountRoot.appendChild(overlay);
  overlay.tabIndex = -1;
  overlay.focus?.({ preventScroll: true });
  document.addEventListener("keydown", onEsc);
  window.addEventListener("message", onFrameMessage);
  window.addEventListener("ark:split-escape", onSplitEscape);

  activeWorkspaces.set(key, { id: key, pluginId: String(pluginId || ""), close, view });
  return { id: key, close, view, overlay };
}
