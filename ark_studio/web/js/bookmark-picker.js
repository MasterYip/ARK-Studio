// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Compact dual-layer Bookmark & Marker Picker (aligned with APK MarkerPickerSheet):
//   Layer 1: Custom Bookmark Folders (`marker:<folderName>`, multi-folder + inline create)
//   Layer 2: Default Marker Groups (compact horizontal glyph chips)
// Supports both floating popover (`openBookmarkPicker`) and inline hover submenu (`mountBookmarkPicker`).

import { h, clear } from "./dom.js";
import { icon, markerIconEl } from "./icons.js";
import { t } from "./i18n.js";
import { api, projectApi } from "./api.js";
import {
  markerGroups,
  markerState,
  toggleMarkerChange,
  removeMarkersChange,
} from "./markers.js";
import {
  validateFolderName,
  extractCustomFolders,
  collectCustomFoldersFromUnits,
  hasAnyBookmark,
  mergeCustomFolderCatalog,
  loadCustomBookmarkFolders,
  rememberCustomBookmarkFolder,
} from "./bookmarks-model.js";
import { currentUsername } from "./users.js";

let openPopover = null; // { el, anchor, close }
const FOLDER_DISCOVERY_TTL_MS = 45_000;
const folderDiscoveryCache = new Map(); // scopeKey -> { ts, folders, promise }

export function invalidateBookmarkFolderDiscovery() {
  folderDiscoveryCache.clear();
}

function unitsFromResp(resp) {
  if (Array.isArray(resp?.items)) return resp.items;
  if (Array.isArray(resp?.units)) return resp.units;
  return Array.isArray(resp) ? resp : [];
}

function projectIdFromCtx(ctx) {
  return String(ctx?.projectId || ctx?.S?.projectId || ctx?.S?.project?.id || "").trim();
}

async function fetchServerCustomFolders(projectId, groups) {
  const units = [];
  if (projectId) {
    const client = projectApi(projectId);
    const first = await client.units({ limit: 500, offset: 0, slim: 1, sort: "updated" });
    const list = unitsFromResp(first);
    units.push(...list);
    const total = Number(first?.total || list.length);
    if (total > list.length && list.length >= 500) {
      try {
        const second = await client.units({ limit: 500, offset: 500, slim: 1, sort: "updated" });
        units.push(...unitsFromResp(second));
      } catch { /* ignore second page failure */ }
    }
  } else {
    let projects = [];
    try {
      const res = await api.projects();
      const raw = Array.isArray(res?.projects) ? res.projects : (Array.isArray(res?.items) ? res.items : (Array.isArray(res) ? res : []));
      projects = raw.filter((p) => p && p.id && p.archived !== true && p.missing !== true).slice(0, 12);
    } catch { /* fall back to default api */ }
    if (projects.length) {
      const settled = await Promise.allSettled(
        projects.map((p) => projectApi(String(p.id)).units({ limit: 500, offset: 0, slim: 1, sort: "updated" })),
      );
      for (const r of settled) {
        if (r.status === "fulfilled") units.push(...unitsFromResp(r.value));
      }
    } else {
      const first = await api.units({ limit: 500, offset: 0, slim: 1, sort: "updated" });
      units.push(...unitsFromResp(first));
    }
  }
  return collectCustomFoldersFromUnits(units, groups);
}

function discoverBookmarkFolders({ ctx = null, knownUnits = [], username = "", groups = null, onFound = null } = {}) {
  const localUnits = [
    ...(Array.isArray(knownUnits) ? knownUnits : []),
    ...(Array.isArray(ctx?.S?.units) ? ctx.S.units : []),
  ];
  const immediate = collectCustomFoldersFromUnits(localUnits, groups);
  for (const name of immediate) rememberCustomBookmarkFolder(username, name, groups);

  const pid = projectIdFromCtx(ctx);
  const scopeKey = `${username}:${pid || "__all__"}`;
  const cached = folderDiscoveryCache.get(scopeKey);
  const now = Date.now();
  if (cached?.folders && now - cached.ts < FOLDER_DISCOVERY_TTL_MS) {
    for (const name of cached.folders) rememberCustomBookmarkFolder(username, name, groups);
    return [...new Set([...immediate, ...cached.folders])];
  }
  const promise = cached?.promise || fetchServerCustomFolders(pid, groups).then((folders) => {
    folderDiscoveryCache.set(scopeKey, { ts: Date.now(), folders, promise: null });
    return folders;
  }).catch(() => {
    folderDiscoveryCache.delete(scopeKey);
    return [];
  });
  folderDiscoveryCache.set(scopeKey, { ts: cached?.ts || 0, folders: cached?.folders || null, promise });
  promise.then((folders) => {
    if (!folders.length) return;
    const before = new Set(loadCustomBookmarkFolders(username));
    let added = false;
    for (const name of folders) {
      rememberCustomBookmarkFolder(username, name, groups);
      if (!before.has(name)) added = true;
    }
    if (added) onFound?.(folders);
  });
  return [...new Set([...immediate, ...(cached?.folders || [])])];
}

export function closeBookmarkPicker() {
  if (openPopover) {
    const fn = openPopover.close;
    openPopover = null;
    fn();
  }
}

function folderErrorText(errorCode) {
  switch (errorCode) {
    case "EMPTY": return t("bookmarks.err_empty");
    case "CONTAINS_COLON": return t("bookmarks.err_colon");
    case "CONTAINS_SPACE": return t("bookmarks.err_space");
    case "TOO_LONG": return t("bookmarks.err_too_long");
    case "CONFLICTS_BUILTIN": return t("bookmarks.err_conflict");
    default: return t("bookmarks.err_invalid");
  }
}

function placePopover(el, anchor, point) {
  const vw = window.innerWidth || 1280;
  const vh = window.innerHeight || 800;
  const w = Math.min(340, vw - 16);
  el.style.width = `${w}px`;
  const r = anchor?.getBoundingClientRect
    ? anchor.getBoundingClientRect()
    : {
      left: Number(point?.x ?? 240),
      top: Number(point?.y ?? 160),
      bottom: Number(point?.y ?? 160),
    };
  const left = Math.max(8, Math.min(r.left, vw - w - 8));
  el.style.left = `${left}px`;
  el.style.top = "0px";
  el.style.bottom = "";
  const popH = Math.min(el.offsetHeight || 340, vh - 24);
  const spaceBelow = vh - r.bottom - 8;
  const spaceAbove = r.top - 8;
  if (spaceBelow >= popH || spaceBelow >= spaceAbove) {
    el.style.top = `${Math.min(vh - popH - 8, r.bottom + 6)}px`;
  } else {
    el.style.top = `${Math.max(8, r.top - popH - 6)}px`;
  }
}

function folderPresence(nodes, tag) {
  const list = Array.isArray(nodes) ? nodes : [];
  if (!list.length) return "none";
  let hits = 0;
  for (const n of list) {
    if (Array.isArray(n?.tags) && n.tags.includes(tag)) hits += 1;
  }
  if (!hits) return "none";
  return hits === list.length ? "all" : "some";
}

function notifyChanged(onCatalogChanged) {
  onCatalogChanged?.();
  if (typeof window !== "undefined") {
    try { window.dispatchEvent(new CustomEvent("ark:bookmarks-changed")); } catch { /* ignore */ }
  }
}

/**
 * Mounts the dual-layer Bookmarks & Markers UI inside `container` (used by both
 * standalone popovers and Graph right-click hover submenus).
 */
export function mountBookmarkPicker(container, {
  ctx = null,
  unitUid = "",
  getTags = null,
  getNodes = null,
  knownFolders = [],
  knownUnits = [],
  applyChange,
  onCatalogChanged = null,
  onClose = null,
  onAfterRender = null,
  showCloseButton = true,
} = {}) {
  const username = currentUsername() || "";
  let draftInput = "";
  let errorMsg = "";
  let discoveredFolders = [];

  const resolveNodes = () => {
    if (typeof getNodes === "function") {
      const list = getNodes();
      if (Array.isArray(list) && list.length) {
        return list.map((n) => ({ ...n, tags: Array.isArray(n?.tags) ? n.tags : [] }));
      }
    }
    const tags = Array.isArray(getTags?.()) ? getTags() : [];
    return [{ tags }];
  };

  const render = () => {
    const groups = markerGroups();
    const nodes = resolveNodes();
    const allTags = nodes.flatMap((n) => n.tags || []);
    const activeCustom = extractCustomFolders(allTags, groups);
    const savedLocal = loadCustomBookmarkFolders(username);
    const catalog = mergeCustomFolderCatalog(savedLocal, [...knownFolders, ...discoveredFolders, ...activeCustom], groups);
    const hasAny = nodes.some((n) => hasAnyBookmark(n.tags));
    const badgeText = nodes.length > 1
      ? t("bookmarks.multi_nodes", { n: nodes.length })
      : (unitUid || nodes[0]?.uid || "");

    clear(container);

    const clearBtn = h("button", {
      type: "button",
      class: "bm-picker-clear",
      disabled: !hasAny,
      onclick: async () => {
        if (!hasAny) return;
        await applyChange(removeMarkersChange(resolveNodes()));
        notifyChanged(onCatalogChanged);
        render();
      },
    }, icon("trash", "sm"), t("bookmarks.clear_all"));

    const closeBtn = showCloseButton && typeof onClose === "function" ? h("button", {
      type: "button",
      class: "bm-picker-close",
      title: t("action.close"),
      "aria-label": t("action.close"),
      onclick: () => onClose(),
    }, icon("x", "sm")) : null;

    container.appendChild(h("div", { class: "bm-picker-head" },
      h("div", { class: "bm-picker-title-wrap" },
        icon("star", "sm"),
        h("span", { class: "bm-picker-title" }, t("bookmarks.picker_title")),
        badgeText ? h("span", { class: "bm-picker-uid" }, badgeText) : null),
      h("div", { class: "bm-picker-head-actions" }, clearBtn, closeBtn)));

    // Layer 1: Custom Bookmark Folders
    const foldersWrap = h("div", { class: "bm-picker-folders" });
    if (catalog.length) {
      for (const name of catalog) {
        const tag = `marker:${name}`;
        const st = folderPresence(nodes, tag);
        const on = st === "all";
        const some = st === "some";
        foldersWrap.appendChild(h("button", {
          type: "button",
          class: `bm-folder-chip${on ? " is-on" : ""}${some ? " is-some" : ""}`,
          "aria-pressed": on ? "true" : (some ? "mixed" : "false"),
          "data-bm-folder": name,
          onclick: async () => {
            rememberCustomBookmarkFolder(username, name, groups);
            const cur = resolveNodes();
            const curState = folderPresence(cur, tag);
            const change = curState === "all" ? { add: [], remove: [tag] } : { add: [tag], remove: [] };
            await applyChange(change);
            notifyChanged(onCatalogChanged);
            render();
          },
        },
          h("span", { class: "bm-folder-glyph", "aria-hidden": "true" }, icon("folder", "xs")),
          h("span", { class: "bm-folder-name" }, name),
          on ? icon("check", "sm") : null));
      }
    } else {
      foldersWrap.appendChild(h("span", { class: "bm-picker-empty-hint" }, t("bookmarks.folders_empty_hint")));
    }

    const input = h("input", {
      type: "text",
      class: "bm-picker-input",
      placeholder: t("bookmarks.new_folder_placeholder"),
      "aria-label": t("bookmarks.new_folder"),
      maxlength: "32",
      value: draftInput,
    });
    input.value = draftInput;

    const createFolder = async () => {
      const v = validateFolderName(input.value, groups);
      if (!v.valid) {
        errorMsg = folderErrorText(v.error);
        draftInput = input.value;
        render();
        container.querySelector(".bm-picker-input")?.focus();
        return;
      }
      errorMsg = "";
      draftInput = "";
      rememberCustomBookmarkFolder(username, v.name, groups);
      invalidateBookmarkFolderDiscovery();
      const targetTag = `marker:${v.name}`;
      if (folderPresence(resolveNodes(), targetTag) !== "all") {
        await applyChange({ add: [targetTag], remove: [] });
      }
      notifyChanged(onCatalogChanged);
      render();
    };

    input.addEventListener("input", () => {
      draftInput = input.value;
      if (errorMsg) {
        errorMsg = "";
        const errEl = container.querySelector(".bm-picker-err");
        if (errEl) errEl.remove();
      }
    });
    input.addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        e.preventDefault();
        e.stopPropagation();
        createFolder();
      } else if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        onClose?.();
      }
    });

    const addBtn = h("button", {
      type: "button",
      class: "bm-picker-add-btn",
      onclick: createFolder,
    }, icon("plus", "sm"), t("bookmarks.create_btn"));

    container.appendChild(h("div", { class: "bm-picker-section" },
      h("div", { class: "bm-picker-sec-label" }, t("bookmarks.my_folders")),
      foldersWrap,
      h("div", { class: "bm-picker-create" }, input, addBtn),
      errorMsg ? h("div", { class: "bm-picker-err" }, errorMsg) : null));

    // Layer 2: Built-in Default Markers (compact horizontal rows)
    const groupsWrap = h("div", { class: "bm-picker-groups" });
    for (const group of groups) {
      const rowChips = group.markers.map((marker) => {
        const st = markerState(nodes, marker.tag);
        const on = st === "all";
        const some = st === "some";
        return h("button", {
          type: "button",
          class: `bm-marker-chip${on ? " is-on" : ""}${some ? " is-some" : ""}`,
          style: { "--bm-color": marker.color || "#f59e0b" },
          title: marker.label,
          "aria-label": marker.label,
          "aria-pressed": on ? "true" : (some ? "mixed" : "false"),
          "data-bm-marker": marker.id,
          onclick: async () => {
            await applyChange(toggleMarkerChange(resolveNodes(), marker.tag));
            notifyChanged(onCatalogChanged);
            render();
          },
        }, h("span", { class: "bm-marker-glyph" }, markerIconEl(marker, "bm-mk-ic")));
      });
      groupsWrap.appendChild(h("div", { class: "bm-picker-group-row" },
        h("span", { class: "bm-picker-group-name" }, group.label),
        h("div", { class: "bm-picker-group-chips" }, ...rowChips)));
    }

    container.appendChild(h("div", { class: "bm-picker-section" },
      h("div", { class: "bm-picker-sec-label" }, t("bookmarks.default_markers")),
      groupsWrap));

    onAfterRender?.();
  };

  discoveredFolders = discoverBookmarkFolders({
    ctx,
    knownUnits,
    username,
    groups: markerGroups(),
    onFound: (found) => {
      discoveredFolders = found;
      if (container.isConnected) render();
    },
  });
  render();
  return { render };
}

/**
 * Opens the compact dual-layer Bookmark & Marker popover anchored to `anchor` or `point` ({ x, y }).
 */
export function openBookmarkPicker({
  anchor = null,
  point = null,
  ctx = null,
  unitUid = "",
  getTags = null,
  getNodes = null,
  knownFolders = [],
  knownUnits = [],
  applyChange,
  onCatalogChanged = null,
} = {}) {
  if ((!anchor && !point) || typeof document === "undefined") return null;
  if (anchor && openPopover && openPopover.anchor === anchor) {
    closeBookmarkPicker();
    return null;
  }
  closeBookmarkPicker();

  const pop = h("div", {
    class: "bm-picker-pop",
    role: "dialog",
    "aria-label": t("bookmarks.picker_title"),
    "data-bm-picker": unitUid || "1",
    onclick: (e) => e.stopPropagation(),
    onmousedown: (e) => e.stopPropagation(),
  });

  const onDocDown = (e) => {
    if (!pop.contains(e.target) && (!anchor || !anchor.contains(e.target))) closeBookmarkPicker();
  };
  const onDocKey = (e) => {
    if (e.key === "Escape") {
      e.preventDefault();
      closeBookmarkPicker();
      anchor?.focus?.();
    }
  };
  const onViewport = () => {
    if (!anchor || document.body.contains(anchor)) placePopover(pop, anchor, point);
    else closeBookmarkPicker();
  };

  document.body.appendChild(pop);
  const { render } = mountBookmarkPicker(pop, {
    ctx,
    unitUid,
    getTags,
    getNodes,
    knownFolders,
    knownUnits,
    applyChange,
    onCatalogChanged,
    onClose: () => closeBookmarkPicker(),
    onAfterRender: () => placePopover(pop, anchor, point),
    showCloseButton: true,
  });

  const cleanup = () => {
    document.removeEventListener("pointerdown", onDocDown, true);
    document.removeEventListener("keydown", onDocKey, true);
    window.removeEventListener("resize", onViewport);
    pop.remove();
  };

  document.addEventListener("pointerdown", onDocDown, true);
  document.addEventListener("keydown", onDocKey, true);
  window.addEventListener("resize", onViewport);

  openPopover = { el: pop, anchor, close: cleanup, refresh: render };
  return openPopover;
}
