// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Workbench "Git Graph" view (T-0559 / T-1010):
// - VS Code–style inline commit detail expanding directly beneath the clicked
//   commit row with continuous output swimlane rails, clickable parent jump,
//   full body, committer and changed files +/- stats;
// - Multi-device same-repo unification with inline device switcher and
//   unreachable repositories sorted strictly to the bottom;
// - Remote branch refs toggle, search filter, ResizeObserver-driven auto
//   column sizing, layered sticky headers, and stateful full-screen modal.
import { h, clear, fmtDateTime } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import {
  GIT_GRAPH_COLUMNS,
  branchNames, computeColumnPlan, normalizeCommitDetail, normalizeGitGraph,
  resolveGitGraphTarget, swimlaneLayout, unifyRepoGroups,
} from "./git-graph-model.js";
import {
  buildDeviceSwitcher, buildInlineDetailRow, deviceLabel, laneSvg, refBadge, repoLabel, sourceLabel,
} from "./git-graph-detail.js";
import { openGitGraphDiffModal } from "./git-graph-diff.js";

const LIMITS = [50, 100, 200, 500];
const COLUMN_KEY = "ark.gitgraph.columns.v2";
const REMOTES_KEY = "ark.gitgraph.remotes.v1";

function loadSavedWidths() {
  const out = {};
  try {
    const saved = JSON.parse(localStorage.getItem(COLUMN_KEY) || "null");
    if (saved && typeof saved === "object") {
      for (const col of GIT_GRAPH_COLUMNS) {
        const v = Number(saved[col.key]);
        if (Number.isFinite(v) && v >= col.min) out[col.key] = Math.round(v);
      }
    }
  } catch { /* storage disabled */ }
  return out;
}

function loadShowRemotes(initial) {
  if (typeof initial === "boolean") return initial;
  try {
    const v = localStorage.getItem(REMOTES_KEY);
    if (v === "0") return false;
    if (v === "1") return true;
  } catch { /* storage disabled */ }
  return true;
}

export function createGitGraphPanel({
  fetchGraph = null, fetchCommit = null, fetchDiff = null,
  repoPath: initialRepo = "", branch: initialBranch = "", limit: initialLimit = 100,
  fullscreen = false, initialSelectedKey = "", initialSelectedDevices = null,
  initialShowRemotes = undefined, initialSearch = "", initialWidth = 0, initialTarget = null,
} = {}) {
  let data = normalizeGitGraph(null), loaded = false, loadedAt = 0, loading = false, error = "";
  let limit = Number(initialLimit) || 100, repoKey = String(initialRepo || ""), branch = String(initialBranch || "");
  let showRemotes = loadShowRemotes(initialShowRemotes), search = String(initialSearch || "");
  let selectedKey = String(initialSelectedKey || "");
  let selectedDevices = initialSelectedDevices && typeof initialSelectedDevices === "object" ? { ...initialSelectedDevices } : {};
  let pendingTarget = initialTarget && typeof initialTarget === "object" ? { ...initialTarget } : null;
  let treeMode = true, userWidths = loadSavedWidths(), containerWidth = Number(initialWidth) || (fullscreen ? 1100 : 900);
  let rowEls = new Map(), repoViews = new Map();
  const detailCache = new Map();

  const root = h("div", { class: "gg-panel", role: "region", "aria-label": t("gitgraph.title") });
  const toolbarHost = h("div", { class: "gg-toolbar" });
  const statusHost = h("div", { class: "gg-status", role: "status", "aria-live": "polite" });
  const bodyHost = h("div", { class: "gg-body" });
  root.append(toolbarHost, statusHost, bodyHost);

  const load = fetchGraph || ((count, remotes) => api.gitGraph(count, remotes));
  const loadCommit = fetchCommit || ((path, hash) => (typeof api.gitGraphCommit === "function" ? api.gitGraphCommit(path, hash) : Promise.resolve(null)));
  const loadDiff = fetchDiff || ((path, hash, file, oldFile) => (typeof api.gitGraphDiff === "function" ? api.gitGraphDiff(path, hash, file, oldFile) : Promise.resolve(null)));
  let diffModal = null;

  function openFileDiff(repo, commit, file, allFiles) {
    diffModal?.close?.();
    diffModal = openGitGraphDiffModal({
      repo, commit, file, files: allFiles, fetchDiff: loadDiff,
      onClose: () => { diffModal = null; },
    });
  }

  function saveWidths() {
    try {
      if (Object.keys(userWidths).length) localStorage.setItem(COLUMN_KEY, JSON.stringify(userWidths));
      else localStorage.removeItem(COLUMN_KEY);
    } catch { /* storage disabled */ }
  }

  function saveRemotesPref() {
    try { localStorage.setItem(REMOTES_KEY, showRemotes ? "1" : "0"); } catch { /* storage disabled */ }
  }

  function measureWidth() {
    const w = Number(bodyHost.getBoundingClientRect?.()?.width || root.getBoundingClientRect?.()?.width) || 0;
    if (w >= 200) containerWidth = Math.round(w);
    return containerWidth;
  }

  function allUnifiedGroups() {
    return unifyRepoGroups(data, { repoKey: "", branch: "", showRemotes, selectedDevices, search: "" });
  }

  function visibleGroups() {
    return unifyRepoGroups(data, { repoKey, branch, showRemotes, selectedDevices, search });
  }

  function branchPool() {
    const groups = unifyRepoGroups(data, { repoKey, branch: "", showRemotes, selectedDevices, search: "" });
    return branchNames(groups.map((g) => g.repo), { showRemotes });
  }

  function ensureCommitDetail(repoPath, hash) {
    const key = `${repoPath}\n${hash}`;
    const existing = detailCache.get(key);
    if (existing && (existing.loading || existing.data)) return;
    detailCache.set(key, { loading: true, data: null, error: "" });
    Promise.resolve()
      .then(() => loadCommit(repoPath, hash))
      .then((raw) => {
        const normalized = normalizeCommitDetail(raw);
        detailCache.set(key, { loading: false, data: normalized, error: "" });
      })
      .catch((err) => {
        detailCache.set(key, { loading: false, data: null, error: err?.message || String(err) });
      })
      .finally(() => {
        if (selectedKey === key) repaintRepoBody(repoPath);
      });
  }

  function copyHash(hash, btn) {
    const done = () => {
      btn?.classList?.add?.("copied");
      setTimeout(() => btn?.classList?.remove?.("copied"), 1200);
    };
    try {
      if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
        navigator.clipboard.writeText(hash).then(done).catch(() => {});
      }
    } catch { /* clipboard unavailable */ }
  }

  function jumpToParent(repoPath, parentHash) {
    const targetKey = `${repoPath}\n${parentHash}`;
    const view = repoViews.get(repoPath);
    if (!view || !view.layout.rows.some((r) => r.commit.hash === parentHash)) return;
    selectedKey = targetKey;
    ensureCommitDetail(repoPath, parentHash);
    repaintRepoBody(repoPath);
    const el = rowEls.get(targetKey);
    el?.scrollIntoView?.({ block: "nearest", behavior: "smooth" });
    el?.focus?.();
  }

  function selectCommit(repo, commit, { toggle = true } = {}) {
    const key = `${repo.path}\n${commit.hash}`;
    const prevPath = selectedKey ? selectedKey.split("\n")[0] : "";
    if (toggle && selectedKey === key) {
      selectedKey = "";
    } else {
      selectedKey = key;
      ensureCommitDetail(repo.path, commit.hash);
    }
    if (prevPath && prevPath !== repo.path) repaintRepoBody(prevPath);
    repaintRepoBody(repo.path);
  }

  function rowsInOrder() {
    return [...rowEls.values()];
  }

  function focusRow(index) {
    const rows = rowsInOrder();
    if (!rows.length) return;
    rows[Math.max(0, Math.min(rows.length - 1, index))].focus();
  }

  function applyTableColumns(view) {
    const plan = computeColumnPlan(measureWidth(), { laneCount: view.layout.laneCount, userWidths });
    view.plan = plan;
    view.table.classList.toggle("is-narrow", plan.narrow);
    view.table.classList.toggle("is-compact", plan.compact);
    for (const col of GIT_GRAPH_COLUMNS) {
      const hidden = plan.hidden.has(col.key);
      const colEl = view.colEls.get(col.key);
      if (colEl) {
        colEl.hidden = hidden;
        colEl.style.display = hidden ? "none" : "";
        colEl.style.width = !hidden && plan.widths[col.key] ? `${plan.widths[col.key]}px` : "";
      }
      const thEl = view.thEls.get(col.key);
      if (thEl) {
        thEl.hidden = hidden;
        thEl.style.display = hidden ? "none" : "";
      }
    }
    view.table.style.minWidth = `${plan.minTableWidth}px`;
    view.table.style.width = plan.fluidDescription ? "100%" : `${plan.minTableWidth}px`;
    return plan;
  }

  function buildCommitRow(group, row, laneCount, plan) {
    const repo = group.repo;
    const commit = row.commit;
    const key = `${repo.path}\n${commit.hash}`;
    const on = key === selectedKey;
    const refs = commit.refs.length
      ? h("span", { class: "gg-refs" }, ...commit.refs.slice(0, 6).map(refBadge))
      : null;
    const overflowTag = row.overflowParents > 0
      ? h("span", { class: "gg-lane-overflow", title: t("gitgraph.lane_overflow", { n: row.overflowParents }) }, `+${row.overflowParents}`)
      : null;
    const cellStyle = (colKey) => (plan.hidden.has(colKey) ? { display: "none" } : {});
    const tr = h("tr", {
      class: `gg-row${on ? " on" : ""}`,
      tabindex: "0",
      role: "row",
      "aria-selected": on ? "true" : "false",
      "aria-expanded": on ? "true" : "false",
      "aria-label": `${commit.short} ${commit.subject || ""}`.trim(),
      dataset: { hash: commit.hash, repo: repo.path },
      onclick: () => selectCommit(repo, commit),
      onkeydown: (event) => {
        if (event.key === "Enter" || event.key === " ") {
          event.preventDefault();
          selectCommit(repo, commit);
        } else if (event.key === "Escape" && selectedKey === key) {
          event.preventDefault();
          selectCommit(repo, commit, { toggle: true });
        } else if (event.key === "ArrowDown") {
          event.preventDefault();
          focusRow(rowsInOrder().indexOf(tr) + 1);
        } else if (event.key === "ArrowUp") {
          event.preventDefault();
          focusRow(rowsInOrder().indexOf(tr) - 1);
        } else if (event.key === "Home") {
          event.preventDefault();
          focusRow(0);
        } else if (event.key === "End") {
          event.preventDefault();
          focusRow(rowsInOrder().length - 1);
        }
      },
    },
      h("td", { class: "gg-graph-cell", role: "gridcell" }, laneSvg(row, laneCount)),
      h("td", { class: "gg-desc-cell", role: "gridcell" },
        h("div", { class: "gg-desc" },
          refs,
          h("span", { class: "gg-subject" }, commit.subject || t("gitgraph.no_subject")),
          overflowTag)),
      h("td", { class: "gg-date", role: "gridcell", style: cellStyle("date") },
        h("time", { datetime: commit.date || "" }, fmtDateTime(commit.date))),
      h("td", { class: "gg-author", role: "gridcell", title: commit.author_email || commit.author, style: cellStyle("author") },
        commit.author || "—"),
      h("td", { class: "gg-commit", role: "gridcell", style: cellStyle("commit") },
        h("code", { class: "gg-hash", title: commit.hash }, commit.short)));
    rowEls.set(key, tr);
    return tr;
  }

  function buildTbodyRows(view) {
    const plan = applyTableColumns(view);
    const repo = view.group.repo;
    const loadedHashes = new Set(view.layout.rows.map((r) => r.commit.hash));
    // Drop stale rowEls for this repo before repopulating.
    for (const key of [...rowEls.keys()]) {
      if (key.startsWith(`${repo.path}\n`)) rowEls.delete(key);
    }
    const out = [];
    for (const row of view.layout.rows) {
      const tr = buildCommitRow(view.group, row, view.layout.laneCount, plan);
      out.push(tr);
      const key = `${repo.path}\n${row.commit.hash}`;
      if (key === selectedKey) {
        out.push(buildInlineDetailRow({
          repo,
          row,
          laneCount: view.layout.laneCount,
          colSpan: plan.colSpan,
          detailState: detailCache.get(key) || null,
          loadedHashes,
          treeMode,
          refBadge,
          onClose: () => { selectedKey = ""; repaintRepoBody(repo.path); },
          onJumpParent: (parentHash) => jumpToParent(repo.path, parentHash),
          onCopyHash: copyHash,
          onToggleTree: () => { treeMode = !treeMode; repaintRepoBody(repo.path); },
          onOpenFileDiff: openFileDiff,
        }));
      }
    }
    return out;
  }

  function repaintRepoBody(repoPath) {
    const view = repoViews.get(repoPath);
    if (!view) return;
    view.tbody.replaceChildren(...buildTbodyRows(view));
  }

  function syncAllTableColumns() {
    for (const view of repoViews.values()) {
      const prevHidden = view.plan ? [...view.plan.hidden].join(",") : "";
      const nextPlan = applyTableColumns(view);
      const nextHidden = [...nextPlan.hidden].join(",");
      if (prevHidden !== nextHidden) {
        view.tbody.replaceChildren(...buildTbodyRows(view));
      }
    }
  }

  function deviceSwitcherEl(group) {
    return buildDeviceSwitcher(group, (id) => {
      selectedDevices[group.repoKey] = id;
      selectedKey = "";
      paint();
    });
  }

  function repoSection(group) {
    const repo = group.repo;
    const sources = (repo.sources || []).map((source) => h("span", { class: "gg-source" }, sourceLabel(source)));
    const unreachableBadge = !repo.ok
      ? h("span", { class: "gg-unreachable-badge" },
        t(repo.availability === "device_unreachable" ? "gitgraph.device.unreachable" : "gitgraph.repo.unavailable"))
      : null;
    const head = h("div", { class: "gg-repo-head" },
      h("span", { class: "gg-repo-icon" }, icon("git", "sm")),
      h("b", { class: "gg-repo-name" }, repoLabel(repo)),
      repo.ok ? h("span", { class: "gg-repo-branch", title: t("gitgraph.current_branch") },
        icon("git", "sm"),
        repo.branch || (repo.detached ? t("gitgraph.detached") : t("gitgraph.no_branch"))) : null,
      unreachableBadge,
      deviceSwitcherEl(group),
      ...sources,
      h("span", { class: "gg-repo-path", title: repo.path }, repo.path));
    const section = h("section", {
      class: `gg-repo${group.anyReachable ? "" : " is-unreachable-repo"}${repo.ok ? "" : " is-device-offline"}`,
      dataset: { repo: repo.path, repoKey: group.repoKey, reachable: repo.ok ? "1" : "0" },
    }, head);

    if (!repo.ok) {
      const msg = repo.availability === "device_unreachable"
        ? t("gitgraph.device_unreachable_desc", { device: deviceLabel(repo), path: repo.path })
        : t("gitgraph.repo_error", { repo: repoLabel(repo), error: repo.error || t("gitgraph.unknown_error") });
      section.appendChild(h("div", { class: "gg-empty error" }, icon("alert", "sm"), h("span", null, msg)));
      return section;
    }
    if (group.empty === "no_commits") {
      section.appendChild(h("div", { class: "gg-empty" }, icon("git", "sm"), h("span", null, t("gitgraph.empty.no_commits"))));
      return section;
    }
    if (group.empty === "branch") {
      section.appendChild(h("div", { class: "gg-empty" }, icon("filter", "sm"),
        h("span", null, t("gitgraph.empty.branch", { branch }))));
      return section;
    }
    if (group.empty === "search") {
      section.appendChild(h("div", { class: "gg-empty" }, icon("search", "sm"),
        h("span", null, t("gitgraph.empty.search", { q: search }))));
      return section;
    }

    const layout = swimlaneLayout(group.commits);
    const colEls = new Map();
    const thEls = new Map();
    const columnHead = (key, label, cls = "") => {
      const th = h("th", { scope: "col", class: cls, dataset: { col: key } },
        label,
        h("span", {
          class: "gg-col-resizer",
          role: "separator",
          "aria-orientation": "vertical",
          "aria-label": t("gitgraph.column_resize", { column: label }),
          title: t("gitgraph.column_resize_hint"),
          dataset: { col: key },
          onpointerdown: (event) => startColumnResize(event, key),
          ondblclick: (event) => { event.stopPropagation(); resetColumnWidth(key); },
        }));
      thEls.set(key, th);
      return th;
    };
    const cols = GIT_GRAPH_COLUMNS.map((col) => {
      const el = h("col", { dataset: { col: col.key } });
      colEls.set(col.key, el);
      return el;
    });
    const tbody = h("tbody");
    const table = h("table", {
      class: "gg-table",
      role: "grid",
      "aria-label": t("gitgraph.table_aria", { repo: repoLabel(repo) }),
    },
      h("colgroup", null, ...cols),
      h("thead", null, h("tr", null,
        columnHead("graph", t("gitgraph.column.graph"), "gg-graph-cell"),
        columnHead("description", t("gitgraph.column.description")),
        columnHead("date", t("gitgraph.column.date"), "gg-date"),
        columnHead("author", t("gitgraph.column.author"), "gg-author"),
        columnHead("commit", t("gitgraph.column.commit"), "gg-commit"))),
      tbody);
    const view = { group, layout, table, tbody, colEls, thEls, plan: null };
    repoViews.set(repo.path, view);
    tbody.replaceChildren(...buildTbodyRows(view));
    section.appendChild(table);
    return section;
  }

  let fs = null;
  function closeFullscreen() {
    if (!fs) return;
    const { overlay, keydown, previous } = fs;
    document.removeEventListener("keydown", keydown, true);
    overlay.remove();
    document.body.classList.remove("gg-fs-open");
    fs = null;
    previous?.focus?.();
  }

  function openFullscreen() {
    if (fs || typeof document === "undefined" || !document.body) return;
    const previous = document.activeElement;
    const full = createGitGraphPanel({
      fetchGraph: load,
      fetchCommit: loadCommit,
      fetchDiff: loadDiff,
      repoPath: repoKey,
      branch,
      limit,
      fullscreen: true,
      initialSelectedKey: selectedKey,
      initialSelectedDevices: selectedDevices,
      initialShowRemotes: showRemotes,
      initialSearch: search,
      initialTarget: pendingTarget,
    });
    const close = h("button", {
      class: "icon-btn", type: "button", title: t("gitgraph.fullscreen_close"),
      "aria-label": t("gitgraph.fullscreen_close"), onclick: closeFullscreen,
    }, icon("x", "sm"));
    const overlay = h("div", {
      class: "gg-fs-overlay", role: "presentation",
      onclick: (event) => { if (event.target === overlay) closeFullscreen(); },
    }, h("div", {
      class: "gg-fs-dialog", role: "dialog", "aria-modal": "true",
      "aria-label": t("gitgraph.fullscreen"),
    },
      h("div", { class: "gg-fs-head" },
        h("b", null, t("gitgraph.fullscreen")),
        h("span", { class: "gg-fs-hint" }, t("gitgraph.fullscreen_hint")),
        close),
      full.el));
    const keydown = (event) => {
      if (event.key === "Escape") { event.preventDefault(); closeFullscreen(); }
    };
    document.addEventListener("keydown", keydown, true);
    document.body.appendChild(overlay);
    document.body.classList.add("gg-fs-open");
    fs = { overlay, keydown, previous };
    close.focus?.();
    Promise.resolve(full.shown()).catch(() => {});
  }

  function resetColumnWidth(key = "") {
    if (key) delete userWidths[key];
    else userWidths = {};
    saveWidths();
    syncAllTableColumns();
    paintToolbar();
  }

  function applyColumnWidth(key, px) {
    const col = GIT_GRAPH_COLUMNS.find((item) => item.key === key);
    if (!col) return;
    userWidths[key] = Math.max(col.min, Math.min(col.max, Math.round(px)));
    saveWidths();
    syncAllTableColumns();
  }

  function startColumnResize(event, key) {
    const th = event.currentTarget?.closest?.("th");
    if (!th) return;
    event.preventDefault();
    event.stopPropagation();
    event.currentTarget.setPointerCapture?.(event.pointerId);
    const startX = event.clientX;
    const startWidth = th.getBoundingClientRect().width;
    const move = (moveEvent) => applyColumnWidth(key, startWidth + moveEvent.clientX - startX);
    const up = () => {
      document.removeEventListener("pointermove", move, true);
      document.removeEventListener("pointerup", up, true);
      document.removeEventListener("pointercancel", up, true);
      document.body.classList.remove("gg-col-resizing");
      paintToolbar();
    };
    document.body.classList.add("gg-col-resizing");
    document.addEventListener("pointermove", move, true);
    document.addEventListener("pointerup", up, true);
    document.addEventListener("pointercancel", up, true);
  }

  function selectControl({ value, label, options, groups = null, onchange, extraClass = "" }) {
    const children = [];
    for (const option of options || []) {
      children.push(h("option", { value: option.value, selected: option.value === value, title: option.title || "" }, option.label));
    }
    for (const grp of groups || []) {
      if (!grp.options?.length) continue;
      children.push(h("optgroup", { label: grp.label }, ...grp.options.map((option) =>
        h("option", { value: option.value, selected: option.value === value, title: option.title || "" }, option.label))));
    }
    return h("select", {
      class: `input sm gg-select ${extraClass}`.trim(),
      "aria-label": label,
      value,
      onchange: (event) => onchange(event.target.value),
    }, ...children);
  }

  function paintToolbar() {
    clear(toolbarHost);
    const allGroups = allUnifiedGroups();
    const reachableOpts = allGroups.filter((g) => g.anyReachable).map((g) => ({
      value: g.repoKey,
      label: g.devices.length > 1 ? `${g.name} (${g.devices.length})` : g.name,
      title: g.repo.path,
    }));
    const unreachableOpts = allGroups.filter((g) => !g.anyReachable).map((g) => ({
      value: g.repoKey,
      label: `${g.name} · ${t("gitgraph.device.unreachable")}`,
      title: g.repo.path,
    }));
    const repoGroups = unreachableOpts.length
      ? [
        ...(reachableOpts.length ? [{ label: t("gitgraph.group.reachable"), options: reachableOpts }] : []),
        { label: t("gitgraph.group.unreachable"), options: unreachableOpts },
      ]
      : null;
    const branches = branchPool().map((name) => ({ value: name, label: name }));
    const remotesToggle = h("label", { class: "gg-check-field", title: t("gitgraph.show_remotes_hint") },
      h("input", {
        type: "checkbox",
        checked: showRemotes,
        dataset: { ggRemotesToggle: "1" },
        onchange: (ev) => {
          showRemotes = Boolean(ev.target.checked);
          saveRemotesPref();
          if (branch && !branchPool().includes(branch)) branch = "";
          paint();
        },
      }),
      h("span", null, t("gitgraph.show_remotes")));

    const searchInput = h("input", {
      class: "input sm gg-search-input",
      type: "search",
      value: search,
      placeholder: t("gitgraph.search_placeholder"),
      "aria-label": t("gitgraph.search_placeholder"),
      dataset: { ggSearch: "1" },
      oninput: (ev) => {
        search = String(ev.target.value || "");
        paintBodyAndStatus();
      },
    });

    const hasCustomCols = Object.keys(userWidths).length > 0;
    toolbarHost.append(...[
      h("label", { class: "gg-field" }, h("span", null, t("gitgraph.repo")),
        selectControl({
          value: repoKey,
          label: t("gitgraph.repo"),
          options: [{ value: "", label: t("gitgraph.all_repos") }, ...(repoGroups ? [] : reachableOpts)],
          groups: repoGroups,
          onchange: (value) => { repoKey = value; branch = ""; selectedKey = ""; paint(); },
        })),
      h("label", { class: "gg-field" }, h("span", null, t("gitgraph.branch")),
        selectControl({
          value: branch,
          label: t("gitgraph.branch"),
          options: [{ value: "", label: t("gitgraph.all_branches") }, ...branches],
          onchange: (value) => { branch = value; selectedKey = ""; paint(); },
        })),
      h("label", { class: "gg-field gg-limit" }, h("span", null, t("gitgraph.limit")),
        selectControl({
          value: String(limit),
          label: t("gitgraph.limit"),
          options: LIMITS.map((n) => ({ value: String(n), label: String(n) })),
          onchange: (value) => { limit = Number(value) || 100; refresh(true); },
        })),
      remotesToggle,
      searchInput,
      h("span", { class: "gg-spacer" }),
      hasCustomCols ? h("button", {
        class: "icon-btn gg-col-reset-btn",
        type: "button",
        title: t("gitgraph.columns_reset"),
        "aria-label": t("gitgraph.columns_reset"),
        onclick: () => resetColumnWidth(""),
      }, icon("columns", "sm")) : null,
      fullscreen ? null : h("button", {
        class: "icon-btn gg-fs-open-btn",
        type: "button",
        title: t("gitgraph.fullscreen_open"),
        "aria-label": t("gitgraph.fullscreen_open"),
        onclick: openFullscreen,
      }, icon("maximize", "sm")),
      h("button", {
        class: "icon-btn",
        type: "button",
        title: t("action.refresh"),
        "aria-label": t("action.refresh"),
        disabled: loading,
        onclick: () => refresh(true),
      }, icon("refresh", "sm")),
    ].filter(Boolean));
  }

  function paintStatus(groups) {
    clear(statusHost);
    if (loading) {
      statusHost.appendChild(h("span", { class: "gg-loading" }, h("span", { class: "spinner" }), t("gitgraph.loading")));
      return;
    }
    if (error) return;
    const count = groups.reduce((sum, group) => sum + group.commits.length, 0);
    const offlineCount = groups.filter((g) => !g.anyReachable).length;
    statusHost.appendChild(h("span", null, t("gitgraph.repo_count", { n: groups.length })));
    statusHost.appendChild(h("span", { class: "gg-sep" }, "·"));
    statusHost.appendChild(h("span", null, t("gitgraph.commits_count", { n: count })));
    if (offlineCount > 0) {
      statusHost.appendChild(h("span", { class: "gg-sep" }, "·"));
      statusHost.appendChild(h("span", { class: "gg-status-unreachable" }, t("gitgraph.unreachable_count", { n: offlineCount })));
    }
  }

  function paintBody(groups) {
    clear(bodyHost);
    rowEls = new Map();
    repoViews = new Map();
    if (error) {
      bodyHost.appendChild(h("div", { class: "gg-empty error" }, icon("alert", "sm"),
        h("div", null, h("b", null, t("gitgraph.error_title")), h("div", null, t("gitgraph.error", { error }))),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => refresh(true) }, t("action.retry"))));
      return;
    }
    if (!loaded) {
      bodyHost.appendChild(h("div", { class: "gg-empty" }, h("span", { class: "spinner" }), t("gitgraph.loading")));
      return;
    }
    if (!data.repos.length) {
      bodyHost.appendChild(h("div", { class: "gg-empty" }, icon("git", "sm"), h("span", null, t("gitgraph.empty.no_repos"))));
      return;
    }
    if (!groups.length) {
      bodyHost.appendChild(h("div", { class: "gg-empty" }, icon("git", "sm"), h("span", null, t("gitgraph.empty.no_repo"))));
      return;
    }
    const reachableGroups = groups.filter((g) => g.anyReachable);
    const unreachableGroups = groups.filter((g) => !g.anyReachable);
    for (const group of reachableGroups) bodyHost.appendChild(repoSection(group));
    if (unreachableGroups.length) {
      bodyHost.appendChild(h("div", { class: "gg-unreachable-divider", dataset: { ggUnreachableDivider: "1" } },
        icon("alert", "sm"),
        h("span", null, t("gitgraph.unreachable_section", { n: unreachableGroups.length }))));
      for (const group of unreachableGroups) bodyHost.appendChild(repoSection(group));
    }
  }

  function paintBodyAndStatus() {
    const groups = visibleGroups();
    if (loaded && selectedKey) {
      const [path, hash] = selectedKey.split("\n");
      const activeGroup = groups.find((g) => g.repo.path === path);
      if (!activeGroup || !activeGroup.commits.some((commit) => commit.hash === hash)) {
        selectedKey = "";
      } else {
        ensureCommitDetail(path, hash);
      }
    }
    paintStatus(groups);
    paintBody(groups);
  }

  function paint() {
    paintToolbar();
    paintBodyAndStatus();
  }

  function refresh(force = false) {
    if (loading) return Promise.resolve();
    if (loaded && !force) return Promise.resolve();
    loading = true;
    error = "";
    paint();
    return Promise.resolve()
      .then(() => load(limit, true))
      .then((raw) => {
        data = normalizeGitGraph(raw);
        loaded = true;
        loadedAt = Date.now();
        detailCache.clear();
        applyPendingTarget();
        const all = allUnifiedGroups();
        if (repoKey && !all.some((g) => g.repoKey === repoKey || g.devices.some((d) => d.path === repoKey))) repoKey = "";
        if (branch && !branchPool().includes(branch)) branch = "";
        if (selectedKey) {
          const [path] = selectedKey.split("\n");
          if (!data.repos.some((repo) => repo.path === path)) selectedKey = "";
        }
      })
      .catch((err) => {
        error = err?.message || String(err);
      })
      .finally(() => {
        loading = false;
        paint();
      });
  }

  function applyPendingTarget() {
    if (!pendingTarget || !loaded) return;
    const resolved = resolveGitGraphTarget(allUnifiedGroups(), pendingTarget);
    if (resolved) {
      repoKey = resolved.repoKey;
      if (resolved.deviceId) selectedDevices[resolved.repoKey] = resolved.deviceId;
      branch = "";
      search = "";
      selectedKey = "";
    }
    pendingTarget = null;
  }

  function focusRepo(target = null) {
    if (!target || typeof target !== "object") return shown();
    pendingTarget = { repoKey: String(target.repoKey || ""), path: String(target.path || ""), hostId: target.hostId != null ? String(target.hostId) : "" };
    if (loaded) { applyPendingTarget(); paint(); return Promise.resolve(); }
    return refresh(false);
  }

  function shown() {
    if (!loaded) return refresh(false);
    if (error || Date.now() - loadedAt > 30_000) return refresh(true);
    return Promise.resolve();
  }

  let resizeObs = null;
  if (typeof ResizeObserver === "function") {
    resizeObs = new ResizeObserver((entries) => {
      const w = Math.round(Number(entries?.[0]?.contentRect?.width) || 0);
      if (w >= 200 && Math.abs(w - containerWidth) >= 8) {
        containerWidth = w;
        syncAllTableColumns();
      }
    });
    resizeObs.observe(bodyHost);
  }

  paint();

  return {
    el: root,
    refresh,
    shown,
    focusRepo,
    openFullscreen,
    resize: (w) => { if (Number(w) >= 200) { containerWidth = Math.round(Number(w)); syncAllTableColumns(); } },
    destroy: () => { resizeObs?.disconnect?.(); diffModal?.close?.(); closeFullscreen(); },
    get loaded() { return loaded; },
    get state() {
      return {
        repoPath: repoKey, repoKey, branch, limit, showRemotes, search,
        selected: selectedKey, selectedDevices: { ...selectedDevices }, data,
      };
    },
  };
}
