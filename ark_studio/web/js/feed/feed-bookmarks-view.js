// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// APK-aligned Bookmarks View (`SimpleBookmarksActivity` parity) for Simple Mode & Full Mode:
// fetches ALL bookmarked/marked units (custom folders `marker:<name>` AND built-in system
// markers) across the active project (with pagination beyond 500 units) or across ALL active
// projects via `/api/projects` in My Board (not limited to pending Needs-you items).

import { h, clear, relativeTime } from "../dom.js";
import { icon, markerGroupIconName, markerIconEl } from "../icons.js";
import { t, hasKey } from "../i18n.js";
import { api, projectApi } from "../api.js";
import { markersFor, markerGroups } from "../markers.js";
import { createMarkerStarButton } from "../marker-actions.js";
import { currentUsername } from "../users.js";
import {
  CUSTOM_FOLDER_GLYPH,
  hasAnyBookmark,
  activeBookmarksForTags,
  collectCustomFoldersFromUnits,
  mergeCustomFolderCatalog,
  matchesMarkerFilter,
  summarizeBookmarkCounts,
  validateFolderName,
  loadCustomBookmarkFolders,
  rememberCustomBookmarkFolder,
  removeCustomBookmarkFolder,
} from "../bookmarks-model.js";

const MAX_ALL_PROJECTS = 24;
const PAGE_LIMIT = 500;
const MAX_SINGLE_PROJECT_PAGES = 4; // up to 2,000 units per project

function typeLabel(type) {
  const key = `type.${type}`;
  return hasKey(key) ? t(key) : String(type || "");
}

function statusLabel(status) {
  const key = `status.${status}`;
  return hasKey(key) ? t(key) : String(status || "");
}

function folderErrText(code) {
  switch (code) {
    case "EMPTY": return t("bookmarks.err_empty");
    case "CONTAINS_COLON": return t("bookmarks.err_colon");
    case "CONTAINS_SPACE": return t("bookmarks.err_space");
    case "TOO_LONG": return t("bookmarks.err_too_long");
    case "CONFLICTS_BUILTIN": return t("bookmarks.err_conflict");
    default: return t("bookmarks.err_invalid");
  }
}

/** Extracts the unit array from a `GET /api/units` response (`items` on server, fallback `units`). */
export function extractUnitsArray(resp) {
  if (Array.isArray(resp?.items)) return resp.items;
  if (Array.isArray(resp?.units)) return resp.units;
  return Array.isArray(resp) ? resp : [];
}

async function fetchMarkedUnitsForProject(proj, { paginate = false } = {}) {
  const client = proj.id ? projectApi(proj.id) : api;
  const first = await client.units({ limit: PAGE_LIMIT, offset: 0, slim: 1, sort: "updated" });
  const collected = [...extractUnitsArray(first)];
  const total = Number(first?.total || collected.length);

  if (paginate && total > collected.length && collected.length >= PAGE_LIMIT) {
    const offsets = [];
    for (let off = PAGE_LIMIT; off < total && offsets.length < MAX_SINGLE_PROJECT_PAGES - 1; off += PAGE_LIMIT) {
      offsets.push(off);
    }
    const rest = await Promise.allSettled(
      offsets.map((offset) => client.units({ limit: PAGE_LIMIT, offset, slim: 1, sort: "updated" })),
    );
    for (const r of rest) {
      if (r.status === "fulfilled") collected.push(...extractUnitsArray(r.value));
    }
  }

  return collected
    .filter((u) => u && hasAnyBookmark(u.tags))
    .map((u) => ({
      ...u,
      uid: String(u.uid || u.id || ""),
      tags: Array.isArray(u.tags) ? u.tags.slice() : [],
      projectId: proj.id || String(u.project_id || ""),
      projectName: proj.name || proj.id || "",
    }));
}

/**
 * Stateful controller for the Bookmarks channel panel inside Simple Home (Simple & Full modes).
 */
export function createBookmarksPanelController({
  ctx,
  projectScoped = false,
  getCurrentProjectId = () => "",
  getProjectOptions = () => [],
  getSelectedProjects = () => new Set(),
  targetCtxFor,
  onOpenUnit,
} = {}) {
  const root = h("div", { class: "bm-panel", "data-bm-panel": "1" });
  let selectedFilter = "all"; // "all" | "folder:<name>" | "group:<id>"
  let items = [];
  let loading = false;
  let loadedOnce = false;
  let lastScopeKey = "";
  let errorText = "";
  let creating = false;
  let createError = "";
  let loadSeq = 0;
  let pendingClickTimer = 0;
  const cancelPendingClick = () => {
    if (pendingClickTimer) { clearTimeout(pendingClickTimer); pendingClickTimer = 0; }
  };
  const openCard = (u) => onOpenUnit?.({
    kind: "node",
    targetKind: "unit",
    uid: u.uid,
    unitUid: u.uid,
    projectId: u.projectId,
    title: u.title || u.uid,
    type: u.type || "",
    status: u.status || "",
    tags: u.tags,
  });

  const projectNameMap = () => {
    const map = new Map();
    for (const p of getProjectOptions() || []) {
      const id = String(p?.id || p?.projectId || "").trim();
      if (id) map.set(id, String(p?.name || p?.label || id));
    }
    return map;
  };

  const currentScopeKey = () => {
    if (projectScoped) return `p:${String(getCurrentProjectId() || "")}`;
    const sel = [...(getSelectedProjects() || [])].sort().join(",");
    return `all:${sel}`;
  };

  const resolveProjectList = async () => {
    const names = projectNameMap();
    if (projectScoped) {
      const pid = String(getCurrentProjectId() || "").trim();
      return pid ? [{ id: pid, name: names.get(pid) || pid }] : [{ id: "", name: "" }];
    }
    const sel = getSelectedProjects();
    if (sel && sel.size) {
      return [...sel].slice(0, MAX_ALL_PROJECTS).map((id) => ({ id, name: names.get(id) || id }));
    }
    // Mirror APK SimpleBookmarksActivity: query ALL active projects from /api/projects
    // (not just projects with pending Needs-you items).
    try {
      const res = await api.projects();
      const raw = Array.isArray(res?.projects) ? res.projects : (Array.isArray(res?.items) ? res.items : (Array.isArray(res) ? res : []));
      const active = raw
        .filter((p) => p && p.id && p.archived !== true && p.missing !== true)
        .map((p) => ({ id: String(p.id), name: String(p.name || p.title || p.id) }));
      if (active.length) return active.slice(0, MAX_ALL_PROJECTS);
    } catch { /* fall back to known options */ }
    const fallback = [...names.entries()].map(([id, name]) => ({ id, name }));
    if (fallback.length) return fallback.slice(0, MAX_ALL_PROJECTS);
    const pid = String(getCurrentProjectId() || "").trim();
    return pid ? [{ id: pid, name: names.get(pid) || pid }] : [{ id: "", name: "" }];
  };

  const load = async ({ silent = false } = {}) => {
    const seq = ++loadSeq;
    const scopeKey = currentScopeKey();
    if (!silent) {
      loading = true;
      errorText = "";
      render();
    }
    try {
      const projects = await resolveProjectList();
      const paginate = projects.length <= 1;
      const settled = await Promise.allSettled(
        projects.map((proj) => fetchMarkedUnitsForProject(proj, { paginate })),
      );
      if (seq !== loadSeq) return;
      const merged = [];
      const seen = new Set();
      for (const r of settled) {
        if (r.status !== "fulfilled") continue;
        for (const u of r.value) {
          const key = `${u.projectId}\n${u.uid}`;
          if (seen.has(key)) continue;
          seen.add(key);
          merged.push(u);
        }
      }
      merged.sort((a, b) => String(b.updated_at || b.created_at || "").localeCompare(String(a.updated_at || a.created_at || ""))
        || String(a.uid || "").localeCompare(String(b.uid || "")));
      items = merged;
      const username = currentUsername() || "";
      const groups = markerGroups();
      for (const name of collectCustomFoldersFromUnits(merged, groups)) {
        rememberCustomBookmarkFolder(username, name, groups);
      }
      loadedOnce = true;
      lastScopeKey = scopeKey;
      loading = false;
      render();
    } catch (err) {
      if (seq !== loadSeq) return;
      loading = false;
      errorText = err?.message || t("simple_feed.error");
      render();
    }
  };

  const render = () => {
    cancelPendingClick();
    clear(root);
    const username = currentUsername() || "";
    const groups = markerGroups();
    const savedLocal = loadCustomBookmarkFolders(username);
    const discovered = collectCustomFoldersFromUnits(items, groups);
    const catalog = mergeCustomFolderCatalog(savedLocal, discovered, groups);
    const { totalBookmarked, folderCounts, groupCounts } = summarizeBookmarkCounts(items, catalog, groups);

    if (selectedFilter.startsWith("folder:")) {
      const fname = selectedFilter.slice("folder:".length);
      if (!catalog.includes(fname)) selectedFilter = "all";
    }

    // Layered filter chip bar matching APK SimpleBookmarksActivity:
    // 1. 全部  2. Custom bookmark folders  3. Divider + ALL built-in system marker groups  4. + 新建收藏夹
    const chipBar = h("div", { class: "bm-chip-bar", role: "tablist", "aria-label": t("bookmarks.tab_title") });
    chipBar.appendChild(h("button", {
      type: "button",
      role: "tab",
      class: `bm-view-chip${selectedFilter === "all" ? " is-active" : ""}`,
      "aria-selected": String(selectedFilter === "all"),
      onclick: () => { selectedFilter = "all"; render(); },
    }, t("bookmarks.filter_all"), h("span", { class: "bm-chip-cnt" }, String(totalBookmarked))));

    if (catalog.length) {
      for (const name of catalog) {
        const key = `folder:${name}`;
        const cnt = folderCounts.get(name) || 0;
        const active = selectedFilter === key;
        const canRemove = cnt === 0 && savedLocal.includes(name);
        chipBar.appendChild(h("button", {
          type: "button",
          role: "tab",
          class: `bm-view-chip is-folder${active ? " is-active" : ""}`,
          "aria-selected": String(active),
          "data-bm-view-folder": name,
          onclick: () => { selectedFilter = key; render(); },
        },
          h("span", { class: "bm-chip-glyph", "aria-hidden": "true" }, icon("folder", "xs")),
          h("span", null, name),
          h("span", { class: "bm-chip-cnt" }, String(cnt)),
          canRemove ? h("span", {
            class: "bm-chip-rm",
            role: "button",
            title: t("bookmarks.remove_empty_folder"),
            "aria-label": t("bookmarks.remove_empty_folder"),
            onclick: (e) => {
              e.stopPropagation();
              removeCustomBookmarkFolder(username, name);
              if (selectedFilter === key) selectedFilter = "all";
              render();
            },
          }, "×") : null));
      }
      chipBar.appendChild(h("span", { class: "bm-chip-sep", "aria-hidden": "true" }));
    }

    // Always show all built-in system marker groups in monochrome ARK gray (matching APK structure)
    for (const group of groups) {
      const cnt = groupCounts.get(group.id) || 0;
      const key = `group:${group.id}`;
      const active = selectedFilter === key;
      chipBar.appendChild(h("button", {
        type: "button",
        role: "tab",
        class: `bm-view-chip is-group${active ? " is-active" : ""}${cnt === 0 ? " is-zero" : ""}`,
        "aria-selected": String(active),
        "data-bm-view-group": group.id,
        onclick: () => { selectedFilter = key; render(); },
      },
        h("span", { class: "bm-chip-glyph", "aria-hidden": "true" }, icon(markerGroupIconName(group.id), "xs")),
        h("span", null, group.label),
        h("span", { class: "bm-chip-cnt" }, String(cnt))));
    }

    chipBar.appendChild(h("button", {
      type: "button",
      class: "bm-view-chip is-create",
      onclick: () => {
        creating = !creating;
        createError = "";
        render();
        if (creating) root.querySelector(".bm-inline-create-input")?.focus();
      },
    }, icon("plus", "xs"), t("bookmarks.new_folder")));

    chipBar.appendChild(h("button", {
      type: "button",
      class: "bm-refresh-btn",
      title: t("action.refresh"),
      "aria-label": t("action.refresh"),
      onclick: () => load({ silent: false }),
    }, icon("refresh", "xs")));

    root.appendChild(chipBar);

    if (creating) {
      const inp = h("input", {
        type: "text",
        class: "bm-inline-create-input",
        placeholder: t("bookmarks.new_folder_placeholder"),
        maxlength: "32",
      });
      const submitNew = () => {
        const v = validateFolderName(inp.value, groups);
        if (!v.valid) {
          createError = folderErrText(v.error);
          render();
          root.querySelector(".bm-inline-create-input")?.focus();
          return;
        }
        rememberCustomBookmarkFolder(username, v.name, groups);
        selectedFilter = `folder:${v.name}`;
        creating = false;
        createError = "";
        render();
      };
      inp.addEventListener("keydown", (e) => {
        if (e.key === "Enter") { e.preventDefault(); submitNew(); }
        else if (e.key === "Escape") { creating = false; createError = ""; render(); }
      });
      root.appendChild(h("div", { class: "bm-inline-create-row" },
        inp,
        h("button", { type: "button", class: "bm-picker-add-btn", onclick: submitNew }, t("bookmarks.create_btn")),
        h("button", { type: "button", class: "bm-picker-close", onclick: () => { creating = false; createError = ""; render(); } }, icon("x", "sm")),
        createError ? h("span", { class: "bm-picker-err" }, createError) : null));
    }

    if (loading && !loadedOnce) {
      root.appendChild(h("div", { class: "sf-empty" }, icon("refresh", "md"), h("b", null, t("bookmarks.loading"))));
      return;
    }
    if (errorText) {
      root.appendChild(h("div", { class: "sf-empty" }, icon("alert", "md"), h("b", null, errorText)));
      return;
    }

    const filtered = items.filter((u) => matchesMarkerFilter(u.tags, selectedFilter, groups));
    if (!filtered.length) {
      root.appendChild(h("div", { class: "sf-empty" },
        icon("star", "md"),
        h("b", null, selectedFilter === "all" ? t("bookmarks.empty_title") : t("bookmarks.folder_empty_title")),
        h("p", { class: "muted" }, t("bookmarks.empty_hint"))));
      return;
    }

    const list = h("div", { class: "bm-card-list" });
    for (const u of filtered) {
      const pCtx = typeof targetCtxFor === "function"
        ? targetCtxFor({ projectId: u.projectId })
        : ctx;
      const activeMarks = activeBookmarksForTags(u.tags, {
        builtinMarkers: markersFor({ tags: u.tags }),
        groups,
      });
      const starBtn = createMarkerStarButton({
        ctx: pCtx,
        unitUid: u.uid,
        initialTags: u.tags,
        resolveTags: async () => u.tags,
        onTagsUpdated: (nextTags) => {
          u.tags = Array.isArray(nextTags) ? nextTags.slice() : [];
          if (!hasAnyBookmark(u.tags)) {
            items = items.filter((x) => !(x.projectId === u.projectId && x.uid === u.uid));
          }
          render();
        },
      });
      const excerpt = String(u.excerpt_plain || u.excerpt || u.body || u.review_note || "").replace(/\s+/g, " ").trim().slice(0, 180);
      const card = h("article", {
        class: "bm-card",
        tabindex: 0,
        "data-bm-uid": u.uid,
        "data-unit-ref": u.uid,
        ...(u.projectId ? { "data-project": u.projectId } : {}),
        onclick: (e) => {
          if (e.target.closest("button, a, input, textarea, select")) return;
          if (e.detail > 1) { cancelPendingClick(); return; }
          cancelPendingClick();
          // Defer single-click briefly so a double-click jumps straight to
          // Editor preview (via unit-menu.js dblclick delegation) without
          // flashing or unmounting the card into the detail view first (T-1024).
          pendingClickTimer = setTimeout(() => { pendingClickTimer = 0; openCard(u); }, 220);
        },
        ondblclick: (e) => {
          if (e.target.closest("button, a, input, textarea, select")) return;
          cancelPendingClick();
        },
        oncontextmenu: () => cancelPendingClick(),
        onkeydown: (e) => {
          if ((e.key === "Enter" || e.key === " ") && e.target === card && !e.altKey && !e.ctrlKey && !e.metaKey) {
            e.preventDefault();
            cancelPendingClick();
            openCard(u);
          }
        },
      },
        h("div", { class: "bm-card-head" },
          h("div", { class: "bm-card-meta" },
            !projectScoped && u.projectName ? h("span", { class: "bm-pill is-proj" }, u.projectName) : null,
            u.type ? h("span", { class: "bm-pill" }, typeLabel(u.type)) : null,
            h("span", { class: "bm-uid" }, u.uid),
            u.status ? h("span", { class: `bm-pill is-status status-${u.status}` }, statusLabel(u.status)) : null,
            (u.updated_at || u.created_at) ? h("span", { class: "bm-time" }, relativeTime(u.updated_at || u.created_at)) : null),
          starBtn),
        h("div", { class: "bm-card-title" }, u.title || u.uid),
        excerpt ? h("div", { class: "bm-card-excerpt" }, excerpt) : null,
        activeMarks.length ? h("div", { class: "bm-card-tags" },
          ...activeMarks.map((m) => h("span", {
            class: `bm-tag-pill${m.custom ? " is-folder" : ""}`,
            style: m.custom ? null : { "--bm-color": m.color || "#6366f1" },
          }, h("span", { class: "bm-tag-glyph" }, markerIconEl(m, "xs")), h("span", null, m.label)))) : null);
      list.appendChild(card);
    }
    root.appendChild(list);
  };

  return {
    element: root,
    ensureLoaded: () => {
      const scopeKey = currentScopeKey();
      if ((!loadedOnce || scopeKey !== lastScopeKey) && !loading) load({ silent: false });
      else render();
    },
    refresh: ({ silent = true } = {}) => load({ silent }),
    render,
  };
}
